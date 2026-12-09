![Laravel Go Metrics Fathom](banners/laravel-go-metrics-fathom.png)

# Laravel Go Metrics Fathom

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-metrics-fathom?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-metrics-fathom/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-metrics-fathom/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-metrics-fathom/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-metrics-fathom?style=flat-square)](LICENSE.md)

[Fathom Analytics](https://usefathom.com) API client for [Laravel for Go](https://go.laravel.com). Read the account, manage sites, events and milestones, run aggregations and fetch current visitors.

The credentials are stored in the database with [laravel-go-settings](https://github.com/jeffersongoncalves/laravel-go-settings), in the same rows as the PHP package (group `metrics-fathom`).

Go port of [jeffersongoncalves/laravel-metrics-fathom](https://github.com/jeffersongoncalves/laravel-metrics-fathom). Where the PHP package returns `null`/`[]` on failure, every call here returns an `error`.

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

> Looking for the tracking script instead? Use [laravel-go-fathom](https://github.com/jeffersongoncalves/laravel-go-fathom).

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-metrics-fathom
```

```go
import (
	metricsfathom "github.com/jeffersongoncalves/laravel-go-metrics-fathom"
	settings "github.com/jeffersongoncalves/laravel-go-settings"
)

laravel.Options{
	Packages: []laravel.Package{settings.New(), metricsfathom.New()},
}
```

## Configuration

| Setting | Env fallback | Default |
|---|---|---|
| `api_token` | `FATHOM_API_TOKEN` | |
| `site_id` | `FATHOM_SITE_ID` | |
| `base_url` | `FATHOM_BASE_URL` | `https://api.usefathom.com/v1` |
| `timezone` | `FATHOM_TIMEZONE` | `UTC` |

An empty setting uses its env var, like the PHP settings migration that seeds them from `.env`. Change them with `settings.Save(ctx, metricsfathom.Settings{...})`.

## Usage

```go
fathom, err := metricsfathom.FromSettings(r)

rows, err := fathom.Aggregate(r, fathom.Query().
	Aggregate(metricsfathom.AggregateVisits, metricsfathom.AggregatePageviews).
	GroupByField(metricsfathom.FieldPathname).
	SortBy(metricsfathom.AggregateVisits, "desc").
	Between("2026-01-01 00:00:00", "2026-01-31 23:59:59").
	Filter(metricsfathom.FieldCountryCode, "is", "BR").
	Limit(10)) // []map[string]any

events := metricsfathom.Events().ForEvent("signup").Aggregate(metricsfathom.AggregateConversions)
fathom.Aggregate(r, events)

visitors, err := fathom.CurrentVisitors(r, "", true) // visitors.Total
page, err := fathom.Sites(r, metricsfathom.Cursor{})  // Page[Site]{Data, HasMore}
fathom.CreateEvent(r, "Signup", "")
```

A site id of `""` uses the `site_id` setting; other empty optional arguments are left out. Sites: `Sites`, `SiteDetails`, `CreateSite`, `UpdateSite`, `DeleteSite`, `WipeSite`. Events: `Events`, `Event`, `CreateEvent`, `UpdateEvent`, `DeleteEvent`, `WipeEvent`. Milestones: `Milestones`, `Milestone`, `CreateMilestone`, `UpdateMilestone`, `DeleteMilestone`. Plus `Account`, and raw `Get`/`Post` (form-encoded, like the PHP client)/`Delete`. Without the database, build a client with `metricsfathom.WithSettings(s)`.

## Errors

`metricsfathom.ErrMissingToken`, `ErrInvalidToken` (401), `ErrRateLimited` (429), `*metricsfathom.APIError{Status, Message}` for any other failure, and the wrapped transport error.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
