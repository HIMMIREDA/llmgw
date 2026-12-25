import {check} from 'k6'
import http from 'k6/http'



export default function () {
    const url = "http://localhost:8080/v1/chat/completions"
    const payload = JSON.stringify({
            model: "mock-model",
            messages: [
                {
                    role: "user",
                    content: "Write a 200-word story"
                }
            ]
    })
    const params = {
        headers: {
            'Content-Type': "application/json"
        }
    }
    const res = http.post(url, payload, params)

    check(res, {
        "response code is 200": (res) => res.status = 200
    })



}