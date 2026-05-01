-- KEYS[1] = reservation key
-- Returns: { 1, payload } when found, { 0, "" } otherwise

local key = KEYS[1]
local payload = redis.call("GET", key)
if not payload then
  return { 0, "" }
end

redis.call("DEL", key)
return { 1, payload }
