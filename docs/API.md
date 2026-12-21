# oerc API

This document is the human-readable reference for the JSON API of the `oerc` server.
It runs under the `/api/v2` prefix, so all endpoints below are relative to the
**base URL**:

```
http://127.0.0.1:8080/api/v2
```

The base URL depends on the `ServerHost` and `ServerPort` configuration values in
`.oerc.yaml`. The machine-readable OpenAPI 3 contract of this API is served by the
server itself at [`/spec/oerc-openapi3.json`](../internal/assets/spec/oerc-openapi3.json)
(e.g. `http://127.0.0.1:8080/spec/oerc-openapi3.json`) and is the authoritative
description of all request and response schemas.

## General conventions

- **Content type**: all endpoints return `application/json`, except `/xmltv` which
  returns `application/xml`.
- **CORS**: every response contains an `Access-Control-Allow-Origin` header. Its value
  is configurable via the `AccessControlAllowOrigin` setting. Without a configuration
  the insecure default `*` is used and a warning is logged.
- **Compression**: all responses may be sent `gzip`-compressed (`Content-Encoding`).
  Clients should be prepared to handle compressed responses.
- **Caching**: the `/program*`, `/log` and `/channel*` endpoints send a
  `Cache-Control: public, max-age=36000` header (10 hours) to support browser caching.
- **Date/time parameters**: parameters named `from`/`to` are RFC3339 timestamps
  (e.g. `2026-12-01T18:30:00Z`). They are converted to the `TimeZone` configured in
  `.oerc.yaml` (default `Europe/Berlin`) before they are compared against the
  program data.

### Errors

Client and server errors are answered with an `Error` object and the appropriate
HTTP status code:

```json
{
  "status": "400",
  "message": "invalid 'from' date time parameter"
}
```

| Status | Meaning |
|--------|---------|
| `400` | Invalid or missing parameter, invalid date range |
| `404` | Unknown id (channel, program entry, log entry) |
| `500` | Internal server error, e.g. a database error |

## System

### `GET /ping`

Simple liveness check, always returns `200`:

```json
{
  "data": "Pong",
  "date": "2026-12-05T18:00:00Z"
}
```

### `GET /status`

Returns aggregated status information about the installation: entity counts
(channels, channel families, program entries, tv shows, image links, log entries,
recommendations), the server version, the current server date time, the time range
of the available program data, the configured `search_days_in_future` (the horizon of
the default `/search` range) and the full lists of channels and channel families.

## Channels

### `GET /channels`

Returns all non-deprecated channels ordered by their `priority`.

```json
{
  "data": [ { "id": 1, "title": "ARD", "priority": 0, "is_deprecated": false, "...": "..." } ],
  "size": 27
}
```

### `PUT /channels`

Reorders channels: accepts a JSON array of `Channel` objects in the desired order and
stores the array index as the new `priority` of every channel. Only the `id` field of
each element is relevant. The request body is limited to 1 MiB. Returns the updated
channel list, like `GET /channels`. Invalid JSON is answered with `400`.

```bash
$ curl -X PUT "http://127.0.0.1:8080/api/v2/channels" \
  -H "Content-Type: application/json" \
  -d '[{"id": 3, "priority": 0}, {"id": 1, "priority": 1}]'
```

### `GET /channel/{channel_id}`

Returns a single non-deprecated channel by its id. `400` for an invalid id, `404` if
the channel does not exist or is deprecated.

## TV shows

### `GET /tv-shows`

Returns all collected tv shows.

## Program

All program endpoints return a `ProgramResponse` envelope:

```json
{
  "from": "2026-12-05T00:00:00Z",
  "to": "2026-12-05T23:59:59Z",
  "channel_id": 0,
  "size": 1234,
  "program_list": [ { "id": 4711, "title": "...", "start_date_time": "...", "...": "..." } ]
}
```

The entries are ordered by `channel_id`. The program endpoints include deprecated
program entries.

### `GET /program`

Returns the program entries of a date range.

| Parameter | Description |
|-----------|-------------|
| `from` | **Required.** Start of the date range (RFC3339). |
| `to` | **Required.** End of the date range (RFC3339). |
| `channel_id` | Optional channel id to restrict the result. `0` or omitted means all channels. |

`to` must be after `from` and the range must not exceed **21 days**, otherwise `400` is
returned. The effective range is capped at 14 days, entries beyond `from + 14 days` are
not returned. An unknown channel id is answered with `404`.

### `GET /program/daily`

Returns today's program (from 00:00:00 to 23:59:59 in the server's local time zone).

### `GET /program/daily/{channel_id}`

Same as `GET /program/daily`, but restricted to a single channel.

### `GET /program/tomorrow`

Returns tomorrow's program.

### `GET /program/tomorrow/{channel_id}`

Same as `GET /program/tomorrow`, but restricted to a single channel.

### `GET /program/yesterday`

Returns yesterday's program.

### `GET /program/yesterday/{channel_id}`

Same as `GET /program/yesterday`, but restricted to a single channel.

### `GET /program/entry/{id}`

Returns a single program entry (including its image links and collision entries) by its
id. `404` if the id is unknown.

## Search

### `GET /search`

Searches the program entries by a query string within an optional time range and an
optional channel filter. The query string (3-150 characters) is matched
case-insensitively against the title and the description of every program entry.
The query string must be valid UTF-8 and must not contain NUL bytes; invalid input
is rejected with `400`.

| Parameter | Description |
|-----------|-------------|
| `query` | **Required.** The search string (3-150 characters, valid UTF-8 without NUL bytes). |
| `from` | Start of the requested time range (RFC3339). Programs overlapping this moment are included. |
| `to` | End of the requested time range (RFC3339). Programs overlapping this moment are included. |
| `channel_id` | Restrict the search to a single channel id, `0` (or omitted) means all channels. |
| `limit` | Maximum number of results, default 250, maximum 5000. |
| `offset` | Skip this many results for pagination, default 0, maximum 100000. |

Time range rules:

- If `from` and `to` are both omitted, the search covers the last 24 hours up to the
  horizon defined by the `SearchDaysInFuture` configuration setting.
- If only one boundary is given, the missing one is placed at the maximum allowed
  distance of 21 days.
- `to` must be after `from` and the range must not exceed **21 days**.
- An entry matches the range if its broadcast time overlaps any moment between `from`
  and `to`. A program that started before `from` but is still running is included.

The response is a JSON array of `ProgramEntry` objects, ordered ascending by
`start_date_time`, or an empty array if nothing matched.

```bash
$ curl "http://127.0.0.1:8080/api/v2/search?query=news&from=2026-12-01T00:00:00Z&to=2026-12-05T23:59:59Z&channel_id=3"
```

## Recommendations

### `GET /recommendations`

Returns the recommendations created by the `oerc search` command, ordered ascending by
`start_date_time`. Each recommendation contains the full `program_entry` it belongs to.

| Parameter | Description |
|-----------|-------------|
| `from` | Optional start (RFC3339), default is the current moment. |
| `limit` | Maximum number of results, default 250, maximum 5000. `0` falls back to the default. |
| `offset` | Number of recommendations to skip for pagination, default 0. |

If `from` is less than 15 minutes in the future, recommendations for programs that are
currently running are included. Future `from` values only return recommendations that
start at or after that moment.

## Keywords

### `GET /keywords`

Returns the configured `SearchKeywords` of the server as a JSON array of strings.

## Logs

### `GET /log`

Returns persistent event-log entries page-wise, `250` entries per page, newest
first. Entries include the fixed context used by the log view:

```json
{
  "elements": [ {
    "id": 108,
    "created_at": "...",
    "level": "info",
    "component": "fetch",
    "source": "ARD",
    "fetch_run_id": "20261220T120001Z-a1b2c3",
    "message": "Fetching 8 channels over 9 days (2026-12-18 to 2026-12-26)"
  } ],
  "size": 250,
  "page": 0,
  "page_count": 5,
  "page_size": 250,
  "entry_count": 1089
}
```

Entries written before context fields were introduced have empty context values.

| Parameter | Description |
|-----------|-------------|
| `page` | Zero-based page number, default 0. Invalid or negative values fall back to 0. |
| `level` | Optional severity filter: `info`, `warn`, or `error`. |
| `component` | Optional component filter, such as `fetch`, `overlap`, or `search`. |
| `source` | Optional Source filter: `ARD`, `ZDF`, `ORF`, or `SRF`. |
| `fetch_run_id` | Optional filter for one fetch run. |

Filters are combined with logical AND and applied before pagination and counts.
Filter values must be valid UTF-8 and must not contain NUL bytes; invalid filter
values are rejected with `400`. Database failures are reported as `500` and the
`elements` field is always an array (`[]` for an empty page or no matches).

### `GET /log/entry/{id}`

Returns a single log entry by its id, `404` if the id is unknown.

## XMLTV export

### `GET /xmltv`

Exports the program data of a date range as an
[XMLTV](https://wiki.xmltv.org/index.php/XMLTVFormat) document
(`application/xml`). The date range is limited to **14 days**.

| Parameter | Description |
|-----------|-------------|
| `from` | **Required.** Start of the date range (RFC3339). |
| `to` | **Required.** End of the date range (RFC3339). |

```bash
$ curl "http://127.0.0.1:8080/api/v2/xmltv?from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00Z"
```

## Other endpoints

- `/` redirects to the browser client at `/client`.
- `/ping` redirects to `/api/v2/ping`.
- `/spec/oerc-openapi3.json` serves the embedded OpenAPI 3 specification.
- `/client` serves the embedded browser client (if `ClientEnabled` is set).
