local bucketKey = KEYS[1]
local burst = tonumber(ARGV[1])
local perSecond = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local bucketExpiresInSeconds = tonumber(ARGV[4])

local vals = redis.call("HMGET", bucketKey, "tokens", "last")
local tokens = tonumber(vals[1])
local last = tonumber(vals[2])

if not tokens or not last then
  tokens = burst
  last = now
else
  local elapsed = math.max(0, now - last)
  tokens = math.min(burst, tokens + elapsed * perSecond)
  last = math.max(now, last)
end

local allowed = 0
local retryAfterSeconds = 0

if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
else
  retryAfterSeconds = (1 - tokens) / perSecond
end

redis.call("HSET", bucketKey, "tokens", tostring(tokens), "last", tostring(last))
redis.call("EXPIRE", bucketKey, bucketExpiresInSeconds)

return {tostring(allowed), tostring(retryAfterSeconds)}