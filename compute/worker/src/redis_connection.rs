use redis::aio::{ConnectionManager, ConnectionManagerConfig};
use std::time::Duration;

/// Setup budget for establishing a new connection.
///
/// The `redis` crate defaults this to **one second**, and it covers DNS
/// resolution, the TCP handshake and the TLS handshake put together. Against a
/// remote managed Redis (Upstash and friends) that is routinely not enough, and
/// the failure surfaces as a bare "timed out" at startup — while every other
/// client in the stack, which has no such aggressive default, connects fine.
const CONNECTION_SETUP_TIMEOUT: Duration = Duration::from_secs(15);

/// Per-command budget. The crate default is 500 ms, which a blocking
/// `XREADGROUP` always exceeds and a remote Redis occasionally does too.
/// Calls the worker must not wait on for long add their own, shorter timeout
/// (see `worker.rs`).
const RESPONSE_TIMEOUT: Duration = Duration::from_secs(30);

/// One reconnection makes the first try plus this many retries, with
/// exponential backoff (100 ms, doubling, at most `RECONNECT_MAX_DELAY`).
/// When they all fail, the next command starts a new reconnection, so the
/// worker keeps trying for as long as it runs; no single call waits on more
/// than one round.
const RECONNECT_RETRIES: usize = 4;
const RECONNECT_MAX_DELAY: Duration = Duration::from_secs(2);

/// Connects to Redis, failing if the first connection cannot be made, so the
/// worker stops at startup when Redis is unreachable.
///
/// The returned manager is cheap to clone, and all clones share one
/// multiplexed connection. When that connection drops, the next command
/// fails and the manager reconnects in the background; commands sent while
/// it reconnects wait for it.
pub async fn connect(client: redis::Client) -> redis::RedisResult<ConnectionManager> {
    let config = ConnectionManagerConfig::new()
        .set_connection_timeout(Some(CONNECTION_SETUP_TIMEOUT))
        .set_response_timeout(Some(RESPONSE_TIMEOUT))
        .set_number_of_retries(RECONNECT_RETRIES)
        .set_max_delay(RECONNECT_MAX_DELAY);
    ConnectionManager::new_with_config(client, config).await
}
