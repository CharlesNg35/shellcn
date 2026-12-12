local call = redis.call

for i = 1, 100000 do
  call("SET", "user:" .. i .. ":name", "User " .. i)
end
for i = 1, 40000 do
  call("HSET", "session:" .. i, "user", i, "ip", "10.0.0." .. (i % 255), "agent", "live-seed")
end
for i = 1, 20000 do
  call("RPUSH", "queue:" .. i, "a", "b", "c")
end
for i = 1, 20000 do
  call("SADD", "tags:" .. i, "red", "green", "blue")
end
for i = 1, 19980 do
  call("ZADD", "leaderboard:" .. i, i, "player-" .. i, i * 2, "player-" .. (i + 1))
end

for i = 1, 20000 do
  call("HSET", "big:hash", "field-" .. i, "value-" .. i)
end
for i = 1, 10000 do
  call("RPUSH", "big:list", "item-" .. i)
end
for i = 1, 5000 do
  call("SADD", "big:set", "member-" .. i)
  call("ZADD", "big:zset", i, "member-" .. i)
end
for i = 1, 1000 do
  call("XADD", "big:stream", "*", "seq", i, "kind", "seed")
end

call("SET", " leading-space", "key starts with a space")
call("SET", "trailing-space ", "key ends with a space")
call("SET", "unicode:héllo:你好:🚀", "unicode key")
call("SET", "binary:value", "\0\1\2\255\254binary\0tail")
call("SET", "binary:key:\255\0", "binary key")
call("SET", "json:doc", '{"name":"live","nested":{"list":[1,2,3]}}')
call("SET", "ttl:short", "expires", "EX", 86400)
call("SET", "big:string", string.rep("0123456789abcdef", 1310720))
call("SET", "live:seed:done", "1")
return call("DBSIZE")
