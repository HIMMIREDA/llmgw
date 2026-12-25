# /// script
# dependencies = ["openai"]
# ///
"""Ask a question about a local image: uv run examples/image.py MODEL IMAGE [QUESTION]"""

import base64
import mimetypes
import sys

from openai import OpenAI

client = OpenAI(base_url="http://localhost:8080/v1", api_key="sk-llmgw-dev-123")
model, path = sys.argv[1:3]
question = sys.argv[3] if len(sys.argv) > 3 else "Describe this image in two sentences."

media_type = mimetypes.guess_type(path)[0]
with open(path, "rb") as file:
    data = base64.b64encode(file.read()).decode()

response = client.chat.completions.create(
    model=model,
    messages=[
        {
            "role": "user",
            "content": [
                {"type": "text", "text": question},
                {"type": "image_url", "image_url": {"url": f"data:{media_type};base64,{data}"}},
            ],
        }
    ],
)
print(response.choices[0].message.content)
