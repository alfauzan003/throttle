import http from 'k6/http';
import { check } from 'k6';

export const options = {
  scenarios: {
    sustained: {
      executor: 'constant-arrival-rate',
      rate: 10000,
      timeUnit: '1s',
      duration: '60s',
      preAllocatedVUs: 200,
      maxVUs: 500,
    },
  },
  thresholds: {
    http_req_duration: ['p(99)<5', 'p(50)<2'],
    http_req_failed: ['rate<0.001'],
  },
};

export default function () {
  const url = `${__ENV.LIMITER_URL || 'http://localhost:8081'}/v1/check`;
  const payload = JSON.stringify({
    key: `u${__VU}-${__ITER}`,
    rule: 'llm_spend_per_minute',
    cost: 0.0001,
  });
  const res = http.post(url, payload, {
    headers: { 'Content-Type': 'application/json' },
  });
  check(res, {
    'status 200 or 429': (r) => r.status === 200 || r.status === 429,
  });
}
