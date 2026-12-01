//! Worker loop: receive a dispatch, report RUNNING, keep heart-beating while
//! the job runs, publish the outcome.
//!
//! Ownership lives in the orchestrator's database lease. The worker only has
//! to keep beating while it works and to stop when its attempt is cancelled.
//!
//! On shutdown (see `shutdown.rs`) it reads no further dispatches; a running
//! job gets the grace period to finish and report, and is otherwise stopped
//! like a cancelled one and reported as `worker_shutdown` (retryable).
//!
//! Redis may drop out at any time. The connection reconnects by itself (see
//! `redis_connection.rs`); every call made while a job runs has a short
//! timeout so that a dead Redis never holds up a cancel, the end of the grace
//! period or a second signal. Once no report has reached Redis for a whole
//! lease the job is abandoned, since the orchestrator has given its attempt
//! up by then.

use crate::error::{ComputeError, Failure};
use crate::job::{self, Context};
use crate::queue::Queue;
use crate::shutdown::Shutdown;
use compute_types::protocol::{Dispatch, JobResult, ResultError, Status, VERSION};
use std::sync::Arc;
use std::sync::atomic::{AtomicU8, Ordering};
use std::time::Duration;
use tokio::time::{Instant, MissedTickBehavior};

/// The orchestrator's lease: an attempt whose worker has not reported for
/// this long is expired and retried elsewhere.
const LEASE: Duration = Duration::from_secs(120);
/// Must stay well under `LEASE`.
const HEARTBEAT: Duration = Duration::from_secs(20);
const CANCEL_POLL: Duration = Duration::from_secs(3);
/// Budget for one Redis call made around a job (heartbeat, cancel check,
/// report). Far below the connection's own 30-second response timeout, which
/// has to fit a blocking read from a remote Redis.
const REDIS_CALL_TIMEOUT: Duration = Duration::from_secs(5);
/// How long to keep retrying a result publication before giving up; the lease
/// then expires and the orchestrator schedules another attempt. A second
/// shutdown signal gives up at once.
const PUBLISH_DEADLINE: Duration = Duration::from_secs(90);
const PUBLISH_RETRY_DELAY: Duration = Duration::from_secs(1);
/// How long one read waits for a dispatch. Short, because the shutdown flag
/// is checked between reads: a pending read is never abandoned (see
/// `shutdown.rs`), so this bounds how long an idle worker takes to stop.
const READ_BLOCK_MS: usize = 1500;

pub struct Worker {
    queue: Queue,
    ctx: Context,
    consumer: String,
    shutdown: Shutdown,
    grace: Duration,
}

/// Why the watcher stopped a running job.
enum Stop {
    /// The attempt was cancelled: stop without reporting.
    Cancelled,
    /// The shutdown grace period ran out: stop and report `worker_shutdown`.
    Shutdown,
    /// No report reached Redis for a whole lease: the orchestrator has
    /// expired the attempt and ignores its result, so stop without reporting.
    LeaseLost,
}

impl Worker {
    pub fn new(queue: Queue, ctx: Context, shutdown: Shutdown, grace: Duration) -> Self {
        let host = std::env::var("HOSTNAME").unwrap_or_else(|_| "unknown".into());
        let consumer = format!(
            "worker-{host}-{}-{}",
            std::process::id(),
            &uuid::Uuid::new_v4().to_string()[..8]
        );
        Self {
            queue,
            ctx,
            consumer,
            shutdown,
            grace,
        }
    }

    /// Reads and runs dispatches until shutdown is requested; returns once
    /// the job in hand (if any) has finished or been stopped and reported.
    pub async fn run(&mut self) -> anyhow::Result<()> {
        println!("Consumer: {}", self.consumer);
        self.queue.ensure_group().await?;
        while !self.shutdown.requested() {
            match self.queue.next(&self.consumer, READ_BLOCK_MS).await {
                Ok(Some(raw)) => {
                    if let Some(dispatch) = parse(&raw) {
                        self.handle(dispatch).await;
                    }
                }
                Ok(None) => {}
                // The stream or group vanished (Redis restarted without
                // persistence): recreate it; lost dispatches are re-sent by
                // the orchestrator.
                Err(e) if e.code() == Some("NOGROUP") => {
                    eprintln!("Consumer group missing; recreating");
                    if let Err(e) = self.queue.ensure_group().await {
                        eprintln!("Recreating consumer group failed: {e}");
                        tokio::time::sleep(Duration::from_secs(1)).await;
                    }
                }
                // The connection reconnects by itself; the next read waits
                // for it.
                Err(e) => {
                    eprintln!("Redis read failed: {e}; retrying");
                    let mut shutdown = self.shutdown.clone();
                    tokio::select! {
                        () = tokio::time::sleep(Duration::from_secs(1)) => {}
                        () = shutdown.wait() => {}
                    }
                }
            }
        }
        println!("Worker stopped");
        Ok(())
    }

    async fn handle(&mut self, dispatch: Dispatch) {
        let attempt = dispatch.attempt_id.clone();
        match bounded(self.queue.is_cancelled(&attempt)).await {
            Ok(true) => {
                println!("Attempt {attempt} was cancelled before it started");
                return;
            }
            Ok(false) => {}
            // Run it: a cancel is checked again every few seconds, and a
            // late result is ignored anyway.
            Err(e) => eprintln!("Cancel check for {attempt} failed: {e}; starting it anyway"),
        }
        println!("Running job {} attempt {attempt}", dispatch.job_id);
        let mut running = JobResult::for_dispatch(&dispatch, Status::Running);
        running.progress = Some(0);
        let mut lease = Lease::new(Instant::now());
        match bounded(self.queue.publish(&running)).await {
            Ok(()) => lease.renewed(Instant::now()),
            Err(e) => {
                lease.failed(Instant::now());
                eprintln!("Failed to report start of {attempt}: {e}");
            }
        }

        let (cancel, cancelled) = tokio::sync::watch::channel(false);
        let progress = Arc::new(AtomicU8::new(0));
        // Set once a source URL has been fetched and stored. Reported at once
        // and on every later message, so that a retry does not fetch again.
        let (fetched, mut fetch_reports) = tokio::sync::watch::channel(None);
        let fetch_outcome = fetch_reports.clone();
        let mut beats = self.queue.clone();
        let watcher_progress = progress.clone();
        let grace = self.shutdown.clone().grace_expired(self.grace);
        let watcher = async {
            tokio::pin!(grace);
            let mut heartbeat = tokio::time::interval(HEARTBEAT);
            heartbeat.set_missed_tick_behavior(MissedTickBehavior::Delay);
            heartbeat.tick().await;
            let mut poll = tokio::time::interval(CANCEL_POLL);
            poll.set_missed_tick_behavior(MissedTickBehavior::Delay);
            let mut fetching = true;
            // Whether the lease is gone after a report of `what`.
            let mut reported = |what: &str, outcome: anyhow::Result<()>| match outcome {
                Ok(()) => {
                    lease.renewed(Instant::now());
                    false
                }
                Err(e) => {
                    let lost = lease.failed(Instant::now());
                    eprintln!(
                        "{what} for {attempt} failed ({} in a row): {e}",
                        lease.failures
                    );
                    lost
                }
            };
            loop {
                tokio::select! {
                    _ = heartbeat.tick() => {
                        running.progress = Some(watcher_progress.load(Ordering::Relaxed));
                        if reported("Heartbeat", bounded(beats.publish(&running)).await) {
                            let _ = cancel.send(true);
                            return Stop::LeaseLost;
                        }
                    }
                    _ = poll.tick() => {
                        match bounded(beats.is_cancelled(&attempt)).await {
                            Ok(true) => {
                                let _ = cancel.send(true);
                                return Stop::Cancelled;
                            }
                            Ok(false) => {}
                            // Keep running: the next poll tries again, and
                            // the lease check above bounds how long the job
                            // can go on without Redis.
                            Err(e) => eprintln!("Cancel check for {attempt} failed: {e}"),
                        }
                    }
                    () = &mut grace => {
                        eprintln!("Attempt {attempt} outlived the shutdown grace period; stopping it");
                        let _ = cancel.send(true);
                        return Stop::Shutdown;
                    }
                    changed = fetch_reports.changed(), if fetching => {
                        if changed.is_err() {
                            fetching = false;
                            continue;
                        }
                        running.source = fetch_reports.borrow_and_update().clone();
                        running.progress = Some(watcher_progress.load(Ordering::Relaxed));
                        let outcome = bounded(beats.publish(&running)).await;
                        if reported("Reporting the fetched source", outcome) {
                            let _ = cancel.send(true);
                            return Stop::LeaseLost;
                        }
                    }
                }
            }
        };
        let job = job::run(&self.ctx, &dispatch, cancelled, progress, fetched);
        tokio::pin!(job);
        let outcome = tokio::select! {
            outcome = &mut job => outcome,
            stop = watcher => {
                // The job kills its compute process and returns once it has
                // been reaped, so the next message is read (or the worker
                // exits) only after this attempt has stopped using CPU.
                let outcome = job.await;
                match stop {
                    // Its outcome is not published.
                    Stop::Cancelled => {
                        println!("Attempt {attempt} was cancelled while running");
                        return;
                    }
                    Stop::LeaseLost => {
                        eprintln!(
                            "No report for {attempt} reached Redis for {LEASE:?}; \
                             its lease has expired, so the job was abandoned"
                        );
                        return;
                    }
                    Stop::Shutdown => after_shutdown(outcome),
                }
            }
        };

        let mut result = JobResult::for_dispatch(&dispatch, Status::Completed);
        result.source = fetch_outcome.borrow().clone();
        match outcome {
            Ok(done) => {
                result.progress = Some(100);
                result.artifact = Some(done.artifact);
                result.resolved_options = done.resolved_options;
                result.target_met = done.target_met;
                result.achieved = done.achieved;
                result.encode_rounds = Some(done.encode_rounds);
                result.compute_ms = Some(done.compute_ms);
            }
            Err(Failure {
                error: ComputeError::Cancelled,
                ..
            }) => {
                println!("Attempt {attempt} cancelled during processing");
                return;
            }
            Err(failure) => {
                let err = &failure.error;
                eprintln!("Attempt {attempt} failed: {err} [{}]", err.code());
                result.status = Status::Failed;
                result.error = Some(ResultError {
                    code: err.code().into(),
                    message: err.to_string(),
                    retryable: err.retryable(),
                });
                result.encode_rounds = failure.encode_rounds;
                result.compute_ms = failure.compute_ms;
            }
        }
        let published = publish_within(PUBLISH_DEADLINE, &mut self.shutdown.clone(), || {
            let mut queue = self.queue.clone();
            let result = &result;
            async move { queue.publish(result).await }
        })
        .await;
        match published {
            Ok(()) => println!("Attempt {attempt}: {:?}", result.status),
            // The lease then expires and the orchestrator retries the attempt.
            Err(GaveUp::Deadline(e)) => eprintln!(
                "Giving up publishing the result of {attempt} after {PUBLISH_DEADLINE:?}: {e}"
            ),
            Err(GaveUp::Forced(e)) => eprintln!(
                "Giving up publishing the result of {attempt} at the second shutdown signal: {e}"
            ),
        }
    }
}

/// Runs one Redis call with `REDIS_CALL_TIMEOUT`.
async fn bounded<T, E: Into<anyhow::Error>>(
    call: impl Future<Output = Result<T, E>>,
) -> anyhow::Result<T> {
    within(REDIS_CALL_TIMEOUT, call).await
}

async fn within<T, E: Into<anyhow::Error>>(
    limit: Duration,
    call: impl Future<Output = Result<T, E>>,
) -> anyhow::Result<T> {
    match tokio::time::timeout(limit, call).await {
        Ok(outcome) => outcome.map_err(Into::into),
        Err(_) => Err(anyhow::anyhow!("no reply from Redis within {limit:?}")),
    }
}

/// When this worker last got a report to Redis. Any `RUNNING` report renews
/// the attempt's lease in the orchestrator.
struct Lease {
    renewed: Instant,
    /// Reports that failed since then.
    failures: u32,
}

impl Lease {
    fn new(now: Instant) -> Self {
        Self {
            renewed: now,
            failures: 0,
        }
    }

    fn renewed(&mut self, now: Instant) {
        self.renewed = now;
        self.failures = 0;
    }

    /// Records a failed report; true once the lease has run out.
    fn failed(&mut self, now: Instant) -> bool {
        self.failures += 1;
        now.saturating_duration_since(self.renewed) >= LEASE
    }
}

#[derive(Debug)]
enum GaveUp {
    /// The deadline passed; holds the last error.
    Deadline(anyhow::Error),
    /// A second shutdown signal arrived; holds the last error.
    Forced(anyhow::Error),
}

/// Calls `publish` until it succeeds, each call bounded by
/// `REDIS_CALL_TIMEOUT`, for at most `limit`. A second shutdown signal stops
/// the retries, but the first call is always made, so that a worker stopped
/// with two signals still reports when Redis is up.
async fn publish_within<F, Fut>(
    limit: Duration,
    shutdown: &mut Shutdown,
    mut publish: F,
) -> Result<(), GaveUp>
where
    F: FnMut() -> Fut,
    Fut: Future<Output = anyhow::Result<()>>,
{
    let deadline = Instant::now() + limit;
    let mut first = true;
    loop {
        let left = deadline.saturating_duration_since(Instant::now());
        let call = within(REDIS_CALL_TIMEOUT.min(left), publish());
        let err = tokio::select! {
            biased;
            outcome = call => match outcome {
                Ok(()) => return Ok(()),
                Err(e) => e,
            },
            () = shutdown.forced(), if !first => {
                return Err(GaveUp::Forced(anyhow::anyhow!("publication interrupted")));
            }
        };
        first = false;
        let left = deadline.saturating_duration_since(Instant::now());
        // No time left for another try after the pause.
        if left <= PUBLISH_RETRY_DELAY {
            return Err(GaveUp::Deadline(err));
        }
        eprintln!("Publishing a result failed: {err}; retrying");
        tokio::select! {
            () = tokio::time::sleep(PUBLISH_RETRY_DELAY) => {}
            () = shutdown.forced() => return Err(GaveUp::Forced(err)),
        }
    }
}

/// The outcome of a job stopped at the end of the shutdown grace period. One
/// that finished meanwhile (uploaded included) or failed on its own is
/// reported as such; one that was stopped becomes `worker_shutdown`, which
/// the orchestrator retries like any retryable failure.
fn after_shutdown(outcome: Result<job::RunOutcome, Failure>) -> Result<job::RunOutcome, Failure> {
    match outcome {
        Err(Failure {
            error: ComputeError::Cancelled,
            encode_rounds,
            compute_ms,
        }) => Err(Failure {
            error: ComputeError::WorkerShutdown,
            encode_rounds,
            compute_ms,
        }),
        other => other,
    }
}

/// Malformed dispatches are logged and dropped; the orchestrator times them out.
fn parse(raw: &str) -> Option<Dispatch> {
    match serde_json::from_str::<Dispatch>(raw) {
        Ok(d)
            if d.v == VERSION
                && uuid::Uuid::parse_str(&d.job_id).is_ok()
                && uuid::Uuid::parse_str(&d.attempt_id).is_ok() =>
        {
            Some(d)
        }
        Ok(d) => {
            eprintln!(
                "Dropping dispatch with unsupported version or ids: v={} job={}",
                d.v, d.job_id
            );
            None
        }
        Err(e) => {
            eprintln!("Dropping unparseable dispatch: {e}");
            None
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_only_current_well_formed_dispatches() {
        let fixture = include_str!("../../../docs/contracts/fixtures/dispatch-v2.json");
        assert!(parse(fixture).is_some());
        let target_fixture =
            include_str!("../../../docs/contracts/fixtures/dispatch-target-v2.json");
        assert!(parse(target_fixture).is_some());
        assert!(parse(&fixture.replace("\"v\": 2", "\"v\": 1")).is_none());
        assert!(parse(&fixture.replace("0198a000-0000-7000-8000-000000000002", "nope")).is_none());
        assert!(parse("{}").is_none());
        // Options that fail to decode reject the whole dispatch.
        assert!(parse(&fixture.replace("\"format\": \"avif\"", "\"format\": \"gif\"")).is_none());
    }

    #[test]
    fn a_job_stopped_at_shutdown_is_a_retryable_worker_shutdown() {
        let stopped = Failure {
            error: ComputeError::Cancelled,
            encode_rounds: None,
            compute_ms: Some(1500),
        };
        let failure = after_shutdown(Err(stopped)).err().unwrap();
        assert_eq!(failure.code(), "worker_shutdown");
        assert!(failure.error.retryable());
        // The time spent before the stop is kept.
        assert_eq!(failure.compute_ms, Some(1500));
        // A job that failed on its own keeps its own error.
        let failure = after_shutdown(Err(ComputeError::ProcessingFailed("x".into()).into()))
            .err()
            .unwrap();
        assert_eq!(failure.code(), "processing_failed");
    }

    #[test]
    fn the_lease_is_lost_only_after_a_whole_lease_without_a_report() {
        let start = Instant::now();
        let mut lease = Lease::new(start);
        // Heartbeats fail for 100 s: still within the lease.
        for beat in 1..=5 {
            assert!(!lease.failed(start + HEARTBEAT * beat));
        }
        assert_eq!(lease.failures, 5);
        // A success resets both the clock and the count.
        lease.renewed(start + Duration::from_secs(110));
        assert_eq!(lease.failures, 0);
        assert!(!lease.failed(start + Duration::from_secs(200)));
        assert!(!lease.failed(start + Duration::from_secs(229)));
        assert!(lease.failed(start + Duration::from_secs(230)));
        assert_eq!(lease.failures, 3);
    }

    fn calls() -> Arc<std::sync::atomic::AtomicU32> {
        Arc::new(std::sync::atomic::AtomicU32::new(0))
    }

    #[tokio::test(start_paused = true)]
    async fn publishing_gives_up_at_the_deadline() {
        let (_trigger, mut shutdown) = crate::shutdown::channel();
        let n = calls();
        let started = Instant::now();
        let outcome = publish_within(PUBLISH_DEADLINE, &mut shutdown, || {
            n.fetch_add(1, Ordering::Relaxed);
            async { Err(anyhow::anyhow!("connection refused")) }
        })
        .await;
        assert!(matches!(outcome, Err(GaveUp::Deadline(_))), "{outcome:?}");
        // Gives up once no pause and try fit before the deadline.
        assert_eq!(started.elapsed(), PUBLISH_DEADLINE - PUBLISH_RETRY_DELAY);
        // One try a second.
        assert_eq!(n.load(Ordering::Relaxed), 90);
    }

    #[tokio::test(start_paused = true)]
    async fn a_redis_that_never_answers_does_not_stretch_the_deadline() {
        let (_trigger, mut shutdown) = crate::shutdown::channel();
        let n = calls();
        let started = Instant::now();
        let outcome = publish_within(PUBLISH_DEADLINE, &mut shutdown, || {
            n.fetch_add(1, Ordering::Relaxed);
            std::future::pending()
        })
        .await;
        assert!(matches!(outcome, Err(GaveUp::Deadline(_))), "{outcome:?}");
        // Gives up once no pause and try fit before the deadline.
        assert_eq!(started.elapsed(), PUBLISH_DEADLINE - PUBLISH_RETRY_DELAY);
        // Each try waits REDIS_CALL_TIMEOUT, then a second before the next.
        assert_eq!(n.load(Ordering::Relaxed), 15);
    }

    #[tokio::test(start_paused = true)]
    async fn a_second_signal_stops_the_retries() {
        let (trigger, mut shutdown) = crate::shutdown::channel();
        trigger.signal();
        let started = Instant::now();
        let publishing = tokio::spawn(async move {
            publish_within(PUBLISH_DEADLINE, &mut shutdown, std::future::pending).await
        });
        tokio::time::sleep(Duration::from_secs(7)).await;
        assert!(
            !publishing.is_finished(),
            "the first signal must not stop it"
        );
        trigger.signal();
        let outcome = publishing.await.unwrap();
        assert!(matches!(outcome, Err(GaveUp::Forced(_))), "{outcome:?}");
        assert_eq!(started.elapsed(), Duration::from_secs(7));
    }

    #[tokio::test(start_paused = true)]
    async fn after_a_second_signal_one_try_is_still_made() {
        let (trigger, mut shutdown) = crate::shutdown::channel();
        trigger.signal();
        trigger.signal();
        let n = calls();
        let outcome = publish_within(PUBLISH_DEADLINE, &mut shutdown, || {
            n.fetch_add(1, Ordering::Relaxed);
            async { Ok(()) }
        })
        .await;
        assert!(outcome.is_ok());
        assert_eq!(n.load(Ordering::Relaxed), 1);

        let started = Instant::now();
        let outcome = publish_within(PUBLISH_DEADLINE, &mut shutdown, std::future::pending).await;
        assert!(matches!(outcome, Err(GaveUp::Forced(_))), "{outcome:?}");
        assert_eq!(started.elapsed(), REDIS_CALL_TIMEOUT);
    }

    #[tokio::test(start_paused = true)]
    async fn publishing_succeeds_once_redis_is_back() {
        let (_trigger, mut shutdown) = crate::shutdown::channel();
        let n = calls();
        let outcome = publish_within(PUBLISH_DEADLINE, &mut shutdown, || {
            let call = n.fetch_add(1, Ordering::Relaxed);
            async move {
                if call < 2 {
                    Err(anyhow::anyhow!("connection refused"))
                } else {
                    Ok(())
                }
            }
        })
        .await;
        assert!(outcome.is_ok());
        assert_eq!(n.load(Ordering::Relaxed), 3);
    }
}
