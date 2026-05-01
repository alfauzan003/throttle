-- KEYS[1] = zset key
-- ARGV[1] = max
-- ARGV[2] = window_seconds
-- ARGV[3] = cost
-- ARGV[4] = now_ms
-- ARGV[5] = mode: check | adjust | quota
-- ARGV[6] = member_base
-- Returns: { allowed, remaining, reset_at_ms }

local key = KEYS[1]
local max_value = tonumber(ARGV[1])
local window_seconds = tonumber(ARGV[2])
local cost = tonumber(ARGV[3])
local now_ms = tonumber(ARGV[4])
local mode = ARGV[5]
local member_base = ARGV[6]
local window_ms = window_seconds * 1000
local window_start = now_ms - window_ms

redis.call("ZREMRANGEBYSCORE", key, "-inf", window_start)

local current = tonumber(redis.call("ZCARD", key))
local units = math.max(0, math.floor(cost + 0.5))

local allowed = 1
if mode == "check" then
  if (current + units) <= max_value then
    for i = 1, units do
      redis.call("ZADD", key, now_ms, member_base .. ":" .. tostring(i))
    end
    current = current + units
  else
    allowed = 0
  end
elseif mode == "adjust" then
  -- sliding-window log reconciliation is best-effort no-op; not used in the current limiter flow
elseif mode == "quota" then
  allowed = 1
end

redis.call("EXPIRE", key, window_seconds + 60)

local oldest = redis.call("ZRANGE", key, 0, 0, "WITHSCORES")
local reset_at_ms = now_ms
if oldest[2] ~= nil then
  reset_at_ms = tonumber(oldest[2]) + window_ms
end

local remaining = max_value - current
return { allowed, tostring(remaining), reset_at_ms }
