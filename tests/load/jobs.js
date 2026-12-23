import http from 'k6/http';
import { check } from 'k6';
import { SharedArray } from 'k6/data';
import { Counter, Rate } from 'k6/metrics';

const BASE_URL = __ENV.BASE_URL || 'http://127.0.0.1:8080';
const TOKEN = __ENV.STORE_A_TOKEN || 'demo-store-a';

const contractFailures = new Rate('contract_failures');
const postRequests = new Counter('post_requests');
const getRequests = new Counter('get_requests');

const seededIDs = new SharedArray('status_ids', function () {
  const raw = open(__ENV.STATUS_IDS_FILE || 'status_ids.json');
  return JSON.parse(raw);
});

export const options = {
  scenarios: {
    warmup: {
      executor: 'constant-arrival-rate',
      rate: 20,
      timeUnit: '1s',
      duration: '30s',
      preAllocatedVUs: 40,
      maxVUs: 80,
      exec: 'mixedRequest',
    },
    plateau_100: {
      executor: 'constant-arrival-rate',
      rate: 100,
      timeUnit: '1s',
      duration: '5m',
      startTime: '30s',
      preAllocatedVUs: 120,
      maxVUs: 300,
      exec: 'mixedRequest',
    },
    plateau_200: {
      executor: 'constant-arrival-rate',
      rate: 200,
      timeUnit: '1s',
      duration: '5m',
      startTime: '5m30s',
      preAllocatedVUs: 220,
      maxVUs: 500,
      exec: 'mixedRequest',
    },
  },
  thresholds: {
    dropped_iterations: ['count==0'],
    contract_failures: ['rate<0.01'],
    'http_req_duration{endpoint:POST}': ['p(95)<250'],
    'http_req_duration{endpoint:GET}': ['p(95)<150'],
  },
};

export function mixedRequest() {
  if (Math.random() < 0.2) {
    postJob();
    return;
  }
  getStatus();
}

function authHeaders(extra) {
  return Object.assign(
    {
      Authorization: `Bearer ${TOKEN}`,
    },
    extra || {},
  );
}

function postJob() {
  const key = `k6-${__VU}-${__ITER}-${Date.now()}`;
  const res = http.post(
    `${BASE_URL}/v1/jobs`,
    JSON.stringify({
      kind: 'sales_report',
      start: '1404-10-01',
      end: '1404-10-02',
    }),
    {
      headers: authHeaders({
        'Content-Type': 'application/json',
        'Idempotency-Key': key,
      }),
      tags: { endpoint: 'POST' },
    },
  );
  postRequests.add(1);
  const ok = check(res, {
    'POST status 202': (r) => r.status === 202,
    'POST has job_id': (r) => {
      try {
        return Boolean(r.json('job_id'));
      } catch (e) {
        return false;
      }
    },
  });
  contractFailures.add(!ok);
}

function getStatus() {
  const id = seededIDs[Math.floor(Math.random() * seededIDs.length)];
  const res = http.get(`${BASE_URL}/v1/jobs/${id}`, {
    headers: authHeaders(),
    tags: { endpoint: 'GET' },
  });
  getRequests.add(1);
  const ok = check(res, {
    'GET status 200': (r) => r.status === 200,
    'GET has status field': (r) => {
      try {
        return Boolean(r.json('status'));
      } catch (e) {
        return false;
      }
    },
  });
  contractFailures.add(!ok);
}
