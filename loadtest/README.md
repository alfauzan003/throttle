# Throttle Load Tests

Run the limiter load test from a different machine than the service host so you do not benchmark the load generator and the limiter on the same CPU.

## Run

```bash
LIMITER_URL=http://localhost:8081 k6 run k6_limiter.js
```

## Output to preserve

- p50 latency
- p99 latency
- sustained request rate

If you publish benchmark numbers later, keep the exported results next to the README so the claims stay reproducible.
