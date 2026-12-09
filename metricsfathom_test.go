package metricsfathom_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	settings "github.com/jeffersongoncalves/laravel-go-settings"

	f "github.com/jeffersongoncalves/laravel-go-metrics-fathom"
)

func newApp(t *testing.T) (*laraveltest.Client, *httpclienttest.Fake) {
	t.Helper()
	client := laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{settings.New(), f.New()},
	}, laraveltest.Env(map[string]string{
		"DATABASE_URL":     "sqlite::memory:",
		"FATHOM_API_TOKEN": "env-token",
		"FATHOM_TIMEZONE":  "America/Sao_Paulo",
	}), laraveltest.RefreshDatabase)
	return client, httpclienttest.New(client)
}

func testSettings() f.Settings {
	s := f.Settings{}.Defaults()
	s.APIToken = "token"
	s.SiteID = "ABCDE"
	return s
}

func TestBuildsTheAggregationQuery(t *testing.T) {
	query := f.Pageviews().
		Aggregate(f.AggregateVisits, f.AggregatePageviews).
		GroupByField(f.FieldPathname).
		SortBy(f.AggregateVisits, "desc").
		Between("2026-01-01 00:00:00", "2026-01-31 23:59:59").
		Limit(5).
		Filter(f.FieldCountryCode, "is", "BR").
		Query(testSettings())
	for key, want := range map[string]string{
		"entity": "pageview", "entity_id": "ABCDE", "aggregates": "visits,pageviews",
		"sort_by": "visits:desc", "timezone": "UTC", "limit": "5",
	} {
		if got := query.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	var filters []map[string]string
	if err := json.Unmarshal([]byte(query.Get("filters")), &filters); err != nil ||
		!reflect.DeepEqual(filters, []map[string]string{{"property": "country_code", "operator": "is", "value": "BR"}}) {
		t.Errorf("filters = %s", query.Get("filters"))
	}

	events := f.Events().ForSite("XYZ").ForEvent("signup").Query(testSettings())
	if events.Get("entity") != "event" || events.Get("site_id") != "XYZ" || events.Get("entity_name") != "signup" {
		t.Errorf("events = %v", events)
	}
}

func TestListsSitesAndAggregates(t *testing.T) {
	client, fake := newApp(t)
	fake.Respond("*", httpclienttest.JSON(map[string]any{
		"data":     []any{map[string]any{"id": "ABCDE", "name": "Acme", "sharing": "private"}},
		"has_more": true,
	}))
	ctx := client.Context()
	fathom := f.WithSettings(testSettings())
	page, err := fathom.Sites(ctx, f.Cursor{})
	if err != nil || !page.HasMore || page.Data[0].Name != "Acme" || page.Data[0].Sharing != "private" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if _, err := fathom.Aggregate(ctx, f.Pageviews().Aggregate(f.AggregateUniques)); err != nil {
		t.Fatal(err)
	}

	sent := fake.Sent()
	if !strings.Contains(sent[0].URL, "/v1/sites?limit=10") || sent[0].Header.Get("Authorization") != "Bearer token" {
		t.Errorf("sites = %s %v", sent[0].URL, sent[0].Header)
	}
	if !strings.Contains(sent[1].URL, "/v1/aggregations?") || !strings.Contains(sent[1].URL, "entity=pageview&entity_id=ABCDE") {
		t.Errorf("aggregations = %s", sent[1].URL)
	}
}

func TestCurrentVisitorsAndErrors(t *testing.T) {
	client, fake := newApp(t)
	ctx := client.Context()
	fake.Respond("current_visitors*", httpclienttest.JSON(map[string]any{"total": 4, "content": []any{}, "referrers": []any{}})).
		Respond("/v1/account", httpclienttest.JSON(map[string]any{}).WithStatus(401)).
		Respond("*", httpclienttest.JSON(map[string]any{"error": "bad site"}).WithStatus(400))

	if visitors, err := f.WithSettings(testSettings()).CurrentVisitors(ctx, "", true); err != nil || visitors.Total != 4 {
		t.Errorf("visitors = %+v, %v", visitors, err)
	}
	if _, err := f.WithSettings(testSettings()).Account(ctx); !errors.Is(err, f.ErrInvalidToken) {
		t.Errorf("account = %v", err)
	}
	if _, err := f.WithSettings(testSettings()).SiteDetails(ctx, ""); err == nil || err.Error() != "Fathom API error (400): bad site" {
		t.Errorf("site = %v", err)
	}
	if _, err := f.WithSettings(f.Settings{}).Account(ctx); !errors.Is(err, f.ErrMissingToken) {
		t.Errorf("no token = %v", err)
	}
}

func TestFromSettingsFallsBackToEnv(t *testing.T) {
	client, _ := newApp(t)
	ctx := client.Context()
	if err := settings.Save(ctx, f.Settings{SiteID: "STORED", BaseURL: "https://fathom.example.com/v1"}); err != nil {
		t.Fatal(err)
	}
	fathom, err := f.FromSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := f.Settings{APIToken: "env-token", SiteID: "STORED", BaseURL: "https://fathom.example.com/v1", Timezone: "America/Sao_Paulo"}
	if got := fathom.Settings(); got != want {
		t.Errorf("settings = %+v", got)
	}
}
