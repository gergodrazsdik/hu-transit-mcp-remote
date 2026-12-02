---
name: hu-transit
description: Answer questions about public transport in Budapest and Hungary with the hu-transit tools (BKK metro, tram, bus, trolleybus and HÉV, MÁV trains, Volánbusz). Use when the user asks when the next tram, bus, metro or train leaves, how to get from one place to another in or around Budapest, which trains run between Hungarian towns on a day, or whether a line is disrupted.
---

# Hungarian public transport

The hu-transit tools read the official BKK FUTÁR API: live data, read-only.

## Pick the tool

| The user asks | Tool |
| --- | --- |
| When does the next tram, bus, metro or train leave from a stop | `departures` |
| How to get from A to B in or around Budapest, now or at a time | `plan_trip` |
| Which trains go between two towns on a day, a timetable | `train_connections` |
| Is a line disrupted, closed or diverted; why departures look wrong | `service_alerts` |
| What a stop is called, or which of several stops is meant | `find_stop` |
| Which stops are near the user, or near a position | `nearby_stops` |

For a journey between towns with a change of train, use `plan_trip`: `train_connections` lists
direct trains only. When departures look wrong (missing, long delays, a line that doesn't show
up), check `service_alerts` for that line before answering.

## Stop names

- Names are Hungarian, and accents matter: `Deák Ferenc tér`, `Széll Kálmán tér`, `Hősök tere`,
  `Kossuth Lajos tér`. Translate the user's English or unaccented name before calling a tool.
- Search with a distinctive part of the name (`Deák`, `Keleti`, `Repülőtér`) rather than a guessed
  full name. Big hubs such as Deák Ferenc tér have many platforms: `find_stop` lists the station
  first, and its id gives the departures of every platform.
- Railway stations: `Budapest-Keleti`, `Budapest-Nyugati`, `Budapest-Déli`, `Kelenföld`. In
  `train_connections` the city name `Budapest` means all four.
- Use ids from `find_stop`; never invent one. If the user names a line, pass it as `line` to
  `departures` instead of filtering the answer yourself.

## Starting point

When a question needs a starting point and the user gave none ("how do I get to Keleti?", "when
is the next tram?"), use their current location: if a location tool or skill is available (as in
the mobile apps), get the position as `lat,lon`. Don't take a home or usual stop from memory
instead, unless the user asks for it. With no location available, ask where they're starting
from.

- For a route, pass the position to `plan_trip` as the origin.
- For "the next tram near me", call `nearby_stops` with the position, pick the nearest stop or
  station that serves the kind of line asked for, and call `departures` with its id. Say which stop
  you used and how far it is. A server without `nearby_stops` (the local hu-transit-mcp): ask
  which stop, or plan a trip from the position.

## Times

All times are Budapest local time (CET or CEST), whatever the user's own time zone. Pass a time
as `2026-11-09T07:30` (no offset) and a day as `2026-11-09`. Work out "tomorrow morning" or
"after work" from today's date in Budapest, and say which time you used when you assumed one.

## Answer briefly

- Departures: line, direction, minutes until departure and the clock time, and a delay or
  cancellation only when there is one. Group by line when there are many; give the next few, not
  the whole board.
- Trips: two or three options, each with departure and arrival time, duration, the lines in
  order with where to change, and walks in minutes. Lead with the soonest sensible option.
- Trains: departure and arrival times, duration and the stations, the soonest first.
- Keep stop names in Hungarian, with an English gloss when it helps. Answer in the user's
  language; ask `service_alerts` for `en` or `hu` to match.
- Don't paste the raw tool output.

## When a call fails

- The server sleeps at night and takes about 20 seconds to wake: if a call times out or the
  server is still connecting, try once more before giving up.
- A rate limit message says when to try again: pass it on.
- An error about the BKK API key is a problem on the server's side, not the user's.
