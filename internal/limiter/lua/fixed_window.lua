-- KEYS[1] = counter key
-- ARGV[1] = max
-- ARGV[2] = window_seconds
-- ARGV[3] = cost
-- ARGV[4] = now_ms
-- ARGV[5] = mode: check | adjust | quota
-- ARGV[6] = adjust_delta
-- Returns: { allowed, remaining, reset_at_ms }

local key = KEYS[1]
local max_value = tonumber(ARGV[1])
local window_seconds = tonumber(ARGV[2])
local cost = tonumber(ARGV[3])
local now_ms = tonumber(ARGV[4])
local mode = ARGV[5]
local adjust_delta = tonumber(ARGV[6] or "0")
local window_ms = window_seconds * 1000

local data = redis.call("HMGET", key, "count", "window_start_ms")
local count = tonumber(data[1])
local window_start_ms = tonumber(data[2])

if count == nil or window_start_ms == nil then
  count = 0
  window_start_ms = now_ms
end

if now_ms >= (window_start_ms + window_ms) then
  count = 0
  window_start_ms = now_ms
end

local allowed = 1
if mode == "check" then
  if (count + cost) <= max_value then
    count = count + cost
  else
    allowed = 0
  end
elseif mode == "adjust" then
  count = count - adjust_delta
  if count < 0 then
    count = 0
  end
elseif mode == "quota" then
  allowed = 1
end

redis.call("HMSET", key, "count", tostring(count), "window_start_ms", tostring(window_start_ms))
redis.call("EXPIRE", key, window_seconds + 60)

local reset_at_ms = window_start_ms + window_ms
local remaining = max_value - count

return { allowed, tostring(remaining), reset_at_ms }
