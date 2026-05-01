# Throttle Algorithms

## Token bucket

Used for cost-based spend limits.

- Supports fractional costs
- Refills continuously
- Can temporarily go negative during reconcile over-debit, which is intentional

## Fixed window

Used for lower-stakes request-count limits such as signup throttles.

- Simple counter with window reset
- Cheap in Redis
- Accepts boundary burstiness as a tradeoff

## Sliding window log

Included for accurate small-window event counting.

- Backed by a Redis sorted set
- Best suited for anomaly-style inspection, not the main spend path
- More memory-intensive than the other two algorithms

## Why Lua

Each algorithm executes as a single Redis Lua script so the state transition stays atomic under concurrency. That is the core mechanism that makes the limiter safe without Go-side locking.
