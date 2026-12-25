import {check} from 'k6'
import http from 'k6/http'


const rate = Number(__ENV.RATE || 1000)
const duration = __ENV.DURATION || '30s'
const stream = __ENV.STREAM === '1'

export const options = {
    thresholds: {
        checks: ['rate>0.99'],
        http_req_failed: ['rate<0.01'],
        http_req_duration: ['p(95)<10'],
        dropped_iterations: ['count==0']
    },
    summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'],
    scenarios: {
        test_chat: {
            executor: 'constant-arrival-rate',
            rate: rate,
            timeUnit: '1s',
            duration: duration,
            preAllocatedVUs: 100,
            maxVUs: 500,
        }
    }
}

export default function () {
    const url = "http://localhost:8080/v1/chat/completions"
    const payload = JSON.stringify({
            model: "mock-model",
            stream: stream,
            messages: [
                {
                    role: "user",
                    content: "Write a 200-word story"
                }
            ]
    })
    const params = {
        headers: {
            'Content-Type': "application/json",
            'Authorization': "Bearer sk-llmgw-dev-123"
        }
    }
    const res = http.post(url, payload, params)

    check(res, {
        "response code is 200": (res) => res.status === 200,
        "response is complete": (res) => !stream || res.body.includes("data: [DONE]")
    })
}
