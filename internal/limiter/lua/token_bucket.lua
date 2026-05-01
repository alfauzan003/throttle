-- KEYS[1] = bucket key
-- ARGV[1] = capacity
-- ARGV[2] = refill_per_sec
-- ARGV[3] = cost
-- ARGV[4] = now_ms
-- ARGV[5] = mode: check | adjust | quota
-- ARGV[6] = adjust_delta
-- Returns: { allowed, remaining, reset_at_ms }

local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local refill = tonumber(ARGV[2])
local cost = tonumber(ARGV[3])
local now_ms = tonumber(ARGV[4])
local mode = ARGV[5]
local adjust_delta = tonumber(ARGV[6] or "0")

local data = redis.call("HMGET", key, "tokens", "last_refill_ms")
local tokens = tonumber(data[1])
local last_refill_ms = tonumber(data[2])

if tokens == nil then
  tokens = capacity
  last_refill_ms = now_ms
end

if refill > 0 and now_ms > last_refill_ms then
  local elapsed = (now_ms - last_refill_ms) / 1000.0
  tokens = math.min(capacity, tokens + (elapsed * refill))
  last_refill_ms = now_ms
end

local allowed = 1
if mode == "check" then
  if cost <= tokens then
    tokens = tokens - cost
  else
    allowed = 0
  end
elseif mode == "adjust" then
  tokens = tokens - adjust_delta
elseif mode == "quota" then
  allowed = 1
end

redis.call("HMSET", key, "tokens", tostring(tokens), "last_refill_ms", tostring(last_refill_ms))

local ttl = 3600
if refill > 0 then
  local refill_time = math.ceil(capacity / refill)
  ttl = math.max(ttl, refill_time + 3600)
end
redis.call("EXPIRE", key, ttl)

local reset_at_ms = now_ms
if refill > 0 and tokens < capacity then
  local need = capacity - tokens
  reset_at_ms = now_ms + math.ceil((need / refill) * 1000)
end

return { allowed, tostring(tokens), reset_at_ms }
