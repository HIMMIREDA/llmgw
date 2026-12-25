# /// script
# dependencies = ["openai"]
# ///
"""Let the model call a Python function: uv run examples/tools.py MODEL"""
import json
import sys

from openai import OpenAI

MAX_ROUNDS = 5

client = OpenAI(base_url="http://localhost:8080/v1", api_key="sk-llmgw-dev-123")
model = sys.argv[1]


def get_weather(city):
    fake_weather = {"Paris": "12°C, rain", "Casablanca": "21°C, sunny"}
    return fake_weather.get(city, "unknown city")


tools = [
    {
        "type": "function",
        "function": {
            "name": "get_weather",
            "description": "Get the current weather in a city",
            "parameters": {
                "type": "object",
                "properties": {"city": {"type": "string", "description": "City name, in English"}},
                "required": ["city"],
            },
        },
    }
]

messages = [{"role": "user", "content": "Is it warmer in Paris or in Casablanca right now?"}]

for _ in range(MAX_ROUNDS):
    response = client.chat.completions.create(model=model, messages=messages, tools=tools)
    message = response.choices[0].message
    if not message.tool_calls:
        print(message.content)
        break

    messages.append(message)
    for call in message.tool_calls:
        result = get_weather(**json.loads(call.function.arguments))
        print(f"{call.function.name}({call.function.arguments}) -> {result}")
        messages.append({"role": "tool", "tool_call_id": call.id, "content": result})
else:
    sys.exit(f"The model still wanted tools after {MAX_ROUNDS} rounds")
