package upload

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"transcoder/server/internal/models"
	"transcoder/server/internal/services/lifecycle"
	"transcoder/server/internal/services/storage"
	"transcoder/server/internal/services/usage"
	"transcoder/server/internal/testutil"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// localS3 signs URLs without contacting any store; Init's single PUT path
// needs nothing else.
func localS3() *storage.S3Service {
	return storage.NewS3Service(s3sdk.New(s3sdk.Options{
		Region:       "auto",
		Credentials:  credentials.NewStaticCredentialsProvider("id", "secret", ""),
		BaseEndpoint: aws.String("https://example.r2.cloudflarestorage.com"),
		UsePathStyle: true,
	}))
}

func newService(db *gorm.DB, s3 *storage.S3Service) *Service {
	return NewService(db, s3, "bucket", lifecycle.NewService(db, s3, "bucket", lifecycle.Policy{}))
}

// uploading sums the declared size of the owner's UPLOADING files.
func uploading(t *testing.T, db *gorm.DB, owner uuid.UUID) (n, bytes int64) {
	t.Helper()
	row := db.Model(&models.File{}).Where("owner_id = ? AND status = ?", owner, models.FileUploading).
		Select("COUNT(*), COALESCE(SUM(size), 0)").Row()
	if err := row.Scan(&n, &bytes); err != nil {
		t.Fatal(err)
	}
	return n, bytes
}

// Concurrent inits of one owner cannot declare more than the storage quota
// between them: the check and the placeholder row share the owner's lock.
func TestInitConcurrentStaysWithinQuota(t *testing.T) {
	db := testutil.OpenDatabase(t)
	const quota, size, callers = 10 << 20, 3 << 20, 12
	s := newService(db, localS3()).WithQuotas(usage.NewQuotas(db, usage.Limits{StorageBytes: quota}))
	owner := uuid.New()

	var wg sync.WaitGroup
	errs := make([]error, callers)
	start := make(chan struct{})
	for i := range callers {
		wg.Go(func() {
			<-start
			_, errs[i] = s.Init(context.Background(), owner, InitInput{Filename: "a.png", Size: size})
		})
	}
	close(start)
	wg.Wait()

	accepted := 0
	for _, err := range errs {
		switch {
		case err == nil:
			accepted++
		case !errors.Is(err, usage.ErrQuotaExceeded):
			t.Errorf("Init: %v", err)
		}
	}
	n, declared := uploading(t, db, owner)
	if declared > quota || accepted != quota/size || n != int64(accepted) {
		t.Fatalf("accepted %d uploads declaring %d bytes in %d rows; quota %d allows %d", accepted, declared, n, quota, quota/size)
	}
}

// A declared size over the limit, MaxInt64 included, is refused before
// anything is written or signed.
func TestInitRejectsOversizedUploads(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := newService(db, localS3()).WithQuotas(usage.NewQuotas(db, usage.Limits{StorageBytes: 10 << 30}))
	owner := uuid.New()
	for _, size := range []int64{DefaultMaxSize + 1, math.MaxInt64} {
		if _, err := s.Init(context.Background(), owner, InitInput{Filename: "a.png", Size: size}); !errors.Is(err, ErrTooLarge) {
			t.Errorf("size %d: want ErrTooLarge, got %v", size, err)
		}
	}
	// At the limit, a multipart upload of 40 parts whose id is recorded.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !r.URL.Query().Has("uploads") {
			t.Errorf("unexpected store call %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `<InitiateMultipartUploadResult><UploadId>up-1</UploadId></InitiateMultipartUploadResult>`)
	}))
	t.Cleanup(srv.Close)
	s.storage = storage.NewS3Service(s3sdk.New(s3sdk.Options{
		Region:       "auto",
		Credentials:  credentials.NewStaticCredentialsProvider("id", "secret", ""),
		BaseEndpoint: aws.String(srv.URL),
		UsePathStyle: true,
	}))
	res, err := s.Init(context.Background(), owner, InitInput{Filename: "a.png", Size: DefaultMaxSize})
	if err != nil {
		t.Fatalf("size at the limit: %v", err)
	}
	var stored models.File
	if err := db.First(&stored, "id = ?", res.File.ID).Error; err != nil {
		t.Fatal(err)
	}
	if res.UploadID != "up-1" || len(res.PartURLs) != 40 || stored.UploadID != "up-1" || stored.Status != models.FileUploading {
		t.Fatalf("upload %q with %d parts, stored %q %s", res.UploadID, len(res.PartURLs), stored.UploadID, stored.Status)
	}
}

// The part arithmetic holds for any positive size: no overflow, never more
// than MaxParts parts.
func TestPartSizeNoOverflow(t *testing.T) {
	for _, size := range []int64{1, minPartSize, MultipartThreshold + 1, DefaultMaxSize, math.MaxInt64 / 2, math.MaxInt64} {
		part := PartSize(size)
		n := ceilDiv(size, part)
		if part < minPartSize || n < 1 || n > MaxParts || (n-1)*part >= size {
			t.Errorf("size %d: part %d, %d parts", size, part, n)
		}
	}
	if n := ceilDiv(DefaultMaxSize, PartSize(DefaultMaxSize)); n != 40 {
		t.Errorf("DefaultMaxSize takes %d parts, want 40", n)
	}
}

// failingS3 answers every store call with 500 and signs with credentials
// that fail, so both the single PUT and the multipart paths fail.
func failingS3(t *testing.T, creds aws.CredentialsProvider) *storage.S3Service {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return storage.NewS3Service(s3sdk.New(s3sdk.Options{
		Region:           "auto",
		Credentials:      creds,
		BaseEndpoint:     aws.String(srv.URL),
		UsePathStyle:     true,
		RetryMaxAttempts: 1,
	}))
}

// When the store cannot start or sign the upload, Init fails and leaves no
// UPLOADING row (and no draft) to count against the quota.
func TestInitStoreFailureLeavesNoUpload(t *testing.T) {
	db := testutil.OpenDatabase(t)
	badCreds := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{}, errors.New("no credentials")
	})
	for name, tc := range map[string]struct {
		s3   *storage.S3Service
		size int64
	}{
		"presign fails":                 {failingS3(t, badCreds), 1 << 20},
		"create multipart upload fails": {failingS3(t, credentials.NewStaticCredentialsProvider("id", "secret", "")), 20 << 20},
	} {
		t.Run(name, func(t *testing.T) {
			s := newService(db, tc.s3).WithQuotas(usage.NewQuotas(db, usage.Limits{StorageBytes: 1 << 30}))
			owner := uuid.New()
			if _, err := s.Init(context.Background(), owner, InitInput{Filename: "a.png", Size: tc.size}); err == nil {
				t.Fatal("Init succeeded against a failing store")
			}
			if n, _ := uploading(t, db, owner); n != 0 {
				t.Fatalf("%d UPLOADING rows left", n)
			}
			var drafts int64
			if err := db.Model(&models.DraftFile{}).Where("owner_id = ?", owner).Count(&drafts).Error; err != nil || drafts != 0 {
				t.Fatalf("%d drafts left (%v)", drafts, err)
			}
			if used, err := usage.StorageUsed(db, owner); err != nil || used != 0 {
				t.Fatalf("storage used = %d (%v), want 0", used, err)
			}
		})
	}
}
