# Throttle Failure Modes

## Redis check failure

Behavior is rule-specific:

- `fail_closed`: deny the request
- `fail_open`: allow the request

Spend protection rules should generally fail closed. Low-stakes anti-abuse rules can fail open.

## Reservation write failure

If a token-bucket check succeeds but writing the reservation fails, the current implementation refunds the provisional debit and returns an error.

## Reconcile after reservation expiry

If the reservation no longer exists, reconcile becomes a no-op and returns success. This keeps reconciliation idempotent and avoids penalizing callers for expired reservation state.

## Invalid config reload

The previous in-memory config remains active if a reload cannot be parsed or validated. The limiter logs a warning and increments `limiter_config_reload_total{result="error"}`.

## Negative balances after reconcile

Negative bucket balances are allowed for token-bucket rules when actual cost exceeds the reserved estimate. Future requests will then deny until refill catches up.
