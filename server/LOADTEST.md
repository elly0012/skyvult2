# Load test results

`cmd/loadtest` plays the game with many simulated players at once. Each player:
- signs up
- keeps the room's live feed and its own `/ws/me` feed open
- picks up or down in every round (or passes when out of points), mostly early, 1 in 20 at the last moment
- checks the wallet and profile every ~15 s and the leaderboard every ~30 s
- posts to community chat now and then (1 player in 10)

**Setup (14 December 2026).** The server was limited to **2 CPU cores** (`GOMAXPROCS=2`), the size of
the recommended VPS, with a fresh database. The tester ran on the same machine, so network time is
not included. Add your players' round trip to the server, typically 80–150 ms from West Africa to
Europe.

## Results after the fixes

| Players at once | Rooms | Pick (p95) | Live update delay (p50 / p95 / p99) | Freezes | Server CPU (of 200 %) | Memory |
|---|---|---|---|---|---|---|
| 1,000 | 4 | 7 ms | 5 / 12 ms / – | 0 | 25–30 % | 160 MB |
| 2,000 | **1** | 12 ms | 10 / 24 ms / – | 0 | 25–40 % | 340 MB |
| 3,000 | 4 | 18 ms | 15 / 38 / 62 ms | 0 | 30–50 % | 500 MB |
| 6,000 (4,800 got in) | 4 | 40 ms | 24 / 72 / 104 ms | 0 | 55–85 % | 715 MB |

(p95 = 95 % of requests were at least this fast; p99 = 99 %.) A **freeze** means a feed went more
than 1.5 s without an update. The 3,000 and 6,000 rows are from the latest code; the 1,000 and 2,000
rows are from before the last two fixes (bounded hashing, settlement outside the lock), which only
make them better.

**Sign-up rush:** a 2-core server handles about **40 sign-ups a second**. In the 6,000-player test
(50 a second for 2 minutes), the rest waited up to 8 s, then got "Lots of people are joining right
now. Please try again in a moment" (1,193 of 6,000). The game stayed smooth for everyone already
playing. A 4-core server doubles the sign-up rate (it hashes 2 passwords at a time instead of 1).

## What the tests found and what changed

| Found | Effect before the fix | Fix |
|---|---|---|
| Every pick re-sent the whole round to everyone in the room, and each update re-counted every viewer and pick | 1,000 players: picks took 1.5–4 s and live updates came 2–4 s late every round; 29 picks missed their round | The pick goes back only to the picker. Everyone else gets it with the next tick (≤ 400 ms). Viewers are counted as they come and go. One encoded message is shared by everyone who sees the same thing |
| The leaderboard re-added every pick of the day on each request, on the database's only connection | 3,000 players: everything queued behind it. Requests timed out at 15 s and live updates stopped | Running score tables updated at settlement, a 10-second leaderboard cache, and separate read-only connections, so reads never wait for writes |
| Unlimited password hashing (19 MB each) | 6,000-player sign-up rush: 2.4 GB of memory, enough to crash a 2 GB VPS, and live rounds froze for up to 17 s | Half the cores hash at once. A queue longer than 8 s answers "try again in a moment" |
| Each round's settlement (and each pick) wrote to the database while holding the game-clock lock | Every 26 s the live charts in all rooms paused while a round was saved: update delay p99 212 ms at 3,000 players and 556 ms at 6,000 (worst 970 ms); 16 picks missed their round | The result is decided at the closing tick, saved in the background, then shown. A pick holds the player's place while it saves, and the round waits for it. Now p99 62 ms and 104 ms (worst 181 ms), 1 late pick. The "First pick" badge check is one statement instead of a read and rewrite |
| Each database write was flushed to disk | slower picks and settlements | `synchronous=NORMAL`, SQLite's recommended setting with WAL. A power cut can lose the last moments of writes, but never corrupts the database |

## Known limits
- **One database writer.** A round's settlement is one transaction for all its picks. At 6,000
  players, a community chat post that arrives during one can wait: p99 506 ms, at worst
  1.1 s. Picks are barely affected (p99 73 ms). Splitting large settlements into batches would fix
  it if it ever matters.
- **The result shows a moment later.** The 4-second result screen starts when the result is saved,
  but ends on the round's usual schedule, so it is shorter by however long the save took (a
  fraction of a second at 6,000 players).

## Run it yourself
Start a separate server with a throwaway database and `SKYVULT_TRUST_PROXY=1`. The tester gives each
player its own made-up address, or the sign-up limit of 5 per hour per address would stop it. Then:

```sh
# The empty keys switch email, SMS and Telegram alerts off, whatever .env / .env.local say.
GOMAXPROCS=2 SKYVULT_ADDR=127.0.0.1:18080 SKYVULT_DB=/tmp/lt.db SKYVULT_TRUST_PROXY=1 SKYVULT_SECRET=x \
  EMAILIT_API_KEY= RESEND_API_KEY= BMS_API_KEY= TELEGRAM_BOT_TOKEN= go run ./cmd/skyvult &
go run ./cmd/loadtest -players 1000 -ramp 60s -duration 3m -pid $(pgrep -f 'skyvult$' | head -1)
```

Useful flags:
- `-rooms demo` puts everyone in one room.
- `-json results.json` saves the numbers.

It refuses any address other than this computer unless you pass `-allow-remote`, because it creates
real accounts. Never point it at the live site.
