// Package metricsfathom is a Fathom Analytics API client for Laravel for Go, with its
// credentials stored in the database: account, sites, events, milestones, aggregations and
// current visitors.
package metricsfathom

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/httpclient"

	settings "github.com/jeffersongoncalves/laravel-go-settings"
)

// Aggregates (Aggregate enum of the PHP package).
const (
	AggregateVisits            = "visits"
	AggregateUniques           = "uniques"
	AggregatePageviews         = "pageviews"
	AggregateAvgDuration       = "avg_duration"
	AggregateBounceRate        = "bounce_rate"
	AggregateConversions       = "conversions"
	AggregateUniqueConversions = "unique_conversions"
	AggregateValue             = "value"
)

// Field groupings (FieldGrouping enum of the PHP package).
const (
	FieldHostname               = "hostname"
	FieldPathname               = "pathname"
	FieldReferrerHostname       = "referrer_hostname"
	FieldReferrer               = "referrer"
	FieldBrowser                = "browser"
	FieldBrowserVersion         = "browser_version"
	FieldCountryCode            = "country_code"
	FieldCity                   = "city"
	FieldDeviceType             = "device_type"
	FieldOperatingSystem        = "operating_system"
	FieldOperatingSystemVersion = "operating_system_version"
	FieldUTMSource              = "utm_source"
	FieldUTMMedium              = "utm_medium"
	FieldUTMCampaign            = "utm_campaign"
	FieldUTMContent             = "utm_content"
	FieldUTMTerm                = "utm_term"
)

// Settings is the metrics-fathom settings group. Empty values fall back to the FATHOM_* env
// vars read by the [Package] (the PHP migration seeds them from there).
type Settings struct {
	APIToken string `json:"api_token"` // FATHOM_API_TOKEN
	SiteID   string `json:"site_id"`   // FATHOM_SITE_ID, the default site
	BaseURL  string `json:"base_url"`  // FATHOM_BASE_URL, default https://api.usefathom.com/v1
	Timezone string `json:"timezone"`  // FATHOM_TIMEZONE, aggregation timezone, default UTC
}

func (Settings) Group() string { return "metrics-fathom" }

func (Settings) Defaults() Settings {
	return Settings{BaseURL: "https://api.usefathom.com/v1", Timezone: "UTC"}
}

var (
	ErrMissingToken = errors.New("Fathom API token is not configured. Set FATHOM_API_TOKEN or the api_token setting.")
	ErrInvalidToken = errors.New("The provided Fathom API token is invalid.")        // HTTP 401
	ErrRateLimited  = errors.New("Fathom API rate limit exceeded. Try again later.") // HTTP 429
)

// APIError is any other failed call.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Fathom API error (%d): %s", e.Status, e.Message)
}

func object(value any) map[string]any { m, _ := value.(map[string]any); return m }

// text returns the first of keys holding a string.
func text(data map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := data[key].(string); ok {
			return s
		}
	}
	return ""
}

func optional(data map[string]any, key string) *string {
	if s, ok := data[key].(string); ok {
		return &s
	}
	return nil
}

type Site struct {
	ID            string
	Name          string
	Sharing       string // none, private or public
	SharePassword *string
}

func SiteFrom(data map[string]any) Site {
	sharing := text(data, "sharing")
	if sharing == "" {
		sharing = "none"
	}
	return Site{ID: text(data, "id"), Name: text(data, "name", "object"), Sharing: sharing, SharePassword: optional(data, "share_password")}
}

type Event struct {
	ID     string
	Name   string
	SiteID string
}

func EventFrom(data map[string]any) Event {
	return Event{ID: text(data, "id"), Name: text(data, "name", "object"), SiteID: text(data, "site_id")}
}

type Milestone struct {
	ID            string
	Name          string
	SiteID        string
	MilestoneDate *string
}

func MilestoneFrom(data map[string]any) Milestone {
	return Milestone{ID: text(data, "id"), Name: text(data, "name", "object"), SiteID: text(data, "site_id"), MilestoneDate: optional(data, "milestone_date")}
}

type CurrentVisitors struct {
	Total     int64
	Content   []any
	Referrers []any
}

// Page is one page of a list endpoint.
type Page[T any] struct {
	Data    []T
	HasMore bool
}

// Cursor paginates the list endpoints. Limit 0 = 10.
type Cursor struct {
	Limit         int
	StartingAfter string
	EndingBefore  string
}

func (c Cursor) query() url.Values {
	q := url.Values{"limit": {strconv.Itoa(cmp.Or(c.Limit, 10))}}
	if c.StartingAfter != "" {
		q.Set("starting_after", c.StartingAfter)
	}
	if c.EndingBefore != "" {
		q.Set("ending_before", c.EndingBefore)
	}
	return q
}

// AggregationQuery is an /aggregations query builder.
type AggregationQuery struct {
	events        bool
	aggregates    []string
	entityID      string
	siteID        string
	entityName    string
	dateGrouping  string
	fieldGrouping string
	sortBy        string
	timezone      string
	dateFrom      string
	dateTo        string
	limit         int
	filters       []map[string]string
}

// Pageviews returns a pageview aggregation query.
func Pageviews() *AggregationQuery { return &AggregationQuery{} }

// Events returns an event aggregation query.
func Events() *AggregationQuery { return &AggregationQuery{events: true} }

func (q *AggregationQuery) Aggregate(aggregates ...string) *AggregationQuery {
	q.aggregates = append(q.aggregates, aggregates...)
	return q
}

// ForSite sets the site: entity_id for pageviews, site_id for events.
func (q *AggregationQuery) ForSite(siteID string) *AggregationQuery {
	if q.events {
		q.siteID = siteID
	} else {
		q.entityID = siteID
	}
	return q
}

func (q *AggregationQuery) ForEvent(eventName string) *AggregationQuery {
	q.entityName = eventName
	return q
}

// GroupByDate groups by hour, day, month or year.
func (q *AggregationQuery) GroupByDate(grouping string) *AggregationQuery {
	q.dateGrouping = grouping
	return q
}

// GroupByField groups by a Field constant.
func (q *AggregationQuery) GroupByField(grouping string) *AggregationQuery {
	q.fieldGrouping = grouping
	return q
}

func (q *AggregationQuery) SortBy(field, direction string) *AggregationQuery {
	q.sortBy = field + ":" + direction
	return q
}

func (q *AggregationQuery) Timezone(timezone string) *AggregationQuery {
	q.timezone = timezone
	return q
}

// From sets the start, Y-m-d H:i:s.
func (q *AggregationQuery) From(date string) *AggregationQuery { q.dateFrom = date; return q }

// To sets the end, Y-m-d H:i:s.
func (q *AggregationQuery) To(date string) *AggregationQuery { q.dateTo = date; return q }

func (q *AggregationQuery) Between(from, to string) *AggregationQuery { return q.From(from).To(to) }

func (q *AggregationQuery) Limit(limit int) *AggregationQuery { q.limit = limit; return q }

// Filter adds a filter. operator: is, is not, is like, is not like, matching, not matching.
func (q *AggregationQuery) Filter(property, operator, value string) *AggregationQuery {
	q.filters = append(q.filters, map[string]string{"property": property, "operator": operator, "value": value})
	return q
}

// Query is the query string, with the settings' site and timezone as defaults.
func (q *AggregationQuery) Query(s Settings) url.Values {
	entity := "pageview"
	if q.events {
		entity = "event"
	}
	params := url.Values{"entity": {entity}, "entity_id": {cmp.Or(q.entityID, s.SiteID)}, "timezone": {cmp.Or(q.timezone, s.Timezone)}}
	if len(q.aggregates) > 0 {
		params.Set("aggregates", strings.Join(q.aggregates, ","))
	}
	for key, value := range map[string]string{
		"site_id": q.siteID, "entity_name": q.entityName, "date_grouping": q.dateGrouping,
		"field_grouping": q.fieldGrouping, "sort_by": q.sortBy, "date_from": q.dateFrom, "date_to": q.dateTo,
	} {
		if value != "" {
			params.Set(key, value)
		}
	}
	if q.limit > 0 {
		params.Set("limit", strconv.Itoa(q.limit))
	}
	if len(q.filters) > 0 {
		data, _ := json.Marshal(q.filters)
		params.Set("filters", string(data))
	}
	return params
}

// Package reads the FATHOM_* env vars, the fallback for empty settings.
type Package struct{ env Settings }

// New returns the package: add it to laravel.Options.Packages, next to settings.New().
func New() *Package { return &Package{} }

// Register reads FATHOM_API_TOKEN, FATHOM_SITE_ID, FATHOM_BASE_URL and FATHOM_TIMEZONE.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	defaults := Settings{}.Defaults()
	p.env = Settings{
		APIToken: env.String("FATHOM_API_TOKEN", ""),
		SiteID:   env.String("FATHOM_SITE_ID", ""),
		BaseURL:  env.String("FATHOM_BASE_URL", defaults.BaseURL),
		Timezone: env.String("FATHOM_TIMEZONE", defaults.Timezone),
	}
	app.Services(p)
	return nil
}

// Fathom is the API client.
type Fathom struct{ settings Settings }

// WithSettings returns a client for s (for use without the database).
func WithSettings(s Settings) *Fathom { return &Fathom{settings: s} }

// FromSettings returns a client from the stored settings, empty values filled from the
// FATHOM_* env vars. The [Package] must be registered.
func FromSettings(ctx context.Context) (*Fathom, error) {
	s, err := settings.Get[Settings](ctx)
	if err != nil {
		return nil, err
	}
	env := laravel.ServicesOf[*Package](ctx).env
	for _, f := range []struct{ value, fallback *string }{
		{&s.APIToken, &env.APIToken}, {&s.SiteID, &env.SiteID}, {&s.BaseURL, &env.BaseURL}, {&s.Timezone, &env.Timezone},
	} {
		if *f.value == "" {
			*f.value = *f.fallback
		}
	}
	return WithSettings(s), nil
}

// Settings returns the client's settings.
func (f *Fathom) Settings() Settings { return f.settings }

func (f *Fathom) request(ctx context.Context, method, endpoint string, query, form url.Values) (any, error) {
	if f.settings.APIToken == "" {
		return nil, ErrMissingToken
	}
	client := httpclient.AcceptJSON().Token(f.settings.APIToken)
	switch method {
	case http.MethodPost:
		client = client.Form(form)
	case http.MethodGet:
		client = client.Query(query)
	}
	res, err := client.Send(ctx, method, strings.TrimRight(f.settings.BaseURL, "/")+"/"+endpoint)
	if err != nil {
		return nil, fmt.Errorf("Fathom request failed: %w", err)
	}
	var data any
	_ = json.Unmarshal(res.Body, &data)
	if res.Failed() {
		switch res.Status {
		case http.StatusUnauthorized:
			return nil, ErrInvalidToken
		case http.StatusTooManyRequests:
			return nil, ErrRateLimited
		}
		message := res.Text()
		switch e := object(data)["error"].(type) {
		case nil:
		case string:
			message = e
		default:
			raw, _ := json.Marshal(e)
			message = string(raw)
		}
		return nil, &APIError{Status: res.Status, Message: message}
	}
	if data == nil {
		return map[string]any{}, nil
	}
	return data, nil
}

// Get is a raw GET, decoded JSON (an empty body is {}).
func (f *Fathom) Get(ctx context.Context, endpoint string, query url.Values) (any, error) {
	return f.request(ctx, http.MethodGet, endpoint, query, nil)
}

// Post is a form-encoded POST, as the PHP client sends it.
func (f *Fathom) Post(ctx context.Context, endpoint string, form url.Values) (any, error) {
	return f.request(ctx, http.MethodPost, endpoint, nil, form)
}

// Delete is a raw DELETE.
func (f *Fathom) Delete(ctx context.Context, endpoint string) (map[string]any, error) {
	data, err := f.request(ctx, http.MethodDelete, endpoint, nil, nil)
	return object(data), err
}

func (f *Fathom) site(siteID string) string { return url.PathEscape(cmp.Or(siteID, f.settings.SiteID)) }

func page[T any](response any, err error, from func(map[string]any) T) (Page[T], error) {
	if err != nil {
		return Page[T]{}, err
	}
	data := object(response)
	items, _ := data["data"].([]any)
	out := Page[T]{Data: make([]T, 0, len(items))}
	out.HasMore, _ = data["has_more"].(bool)
	for _, item := range items {
		out.Data = append(out.Data, from(object(item)))
	}
	return out, nil
}

func one[T any](response any, err error, from func(map[string]any) T) (T, error) {
	if err != nil {
		var zero T
		return zero, err
	}
	return from(object(response)), nil
}

func (f *Fathom) Account(ctx context.Context) (map[string]any, error) {
	data, err := f.Get(ctx, "account", nil)
	return object(data), err
}

func (f *Fathom) Sites(ctx context.Context, cursor Cursor) (Page[Site], error) {
	data, err := f.Get(ctx, "sites", cursor.query())
	return page(data, err, SiteFrom)
}

// SiteDetails returns one site; "" = the default site.
func (f *Fathom) SiteDetails(ctx context.Context, siteID string) (Site, error) {
	data, err := f.Get(ctx, "sites/"+f.site(siteID), nil)
	return one(data, err, SiteFrom)
}

// CreateSite creates a site. sharing: none, private or public; sharePassword "" = none.
func (f *Fathom) CreateSite(ctx context.Context, name, sharing, sharePassword string) (Site, error) {
	form := url.Values{"name": {name}, "sharing": {sharing}}
	if sharePassword != "" {
		form.Set("share_password", sharePassword)
	}
	data, err := f.Post(ctx, "sites", form)
	return one(data, err, SiteFrom)
}

// UpdateSite changes the non-empty fields.
func (f *Fathom) UpdateSite(ctx context.Context, siteID, name, sharing, sharePassword string) (Site, error) {
	form := url.Values{}
	for key, value := range map[string]string{"name": name, "sharing": sharing, "share_password": sharePassword} {
		if value != "" {
			form.Set(key, value)
		}
	}
	data, err := f.Post(ctx, "sites/"+url.PathEscape(siteID), form)
	return one(data, err, SiteFrom)
}

func (f *Fathom) DeleteSite(ctx context.Context, siteID string) (map[string]any, error) {
	return f.Delete(ctx, "sites/"+url.PathEscape(siteID))
}

// WipeSite deletes all of a site's data.
func (f *Fathom) WipeSite(ctx context.Context, siteID string) (map[string]any, error) {
	return f.Delete(ctx, "sites/"+url.PathEscape(siteID)+"/data")
}

func (f *Fathom) Events(ctx context.Context, siteID string, cursor Cursor) (Page[Event], error) {
	data, err := f.Get(ctx, "sites/"+f.site(siteID)+"/events", cursor.query())
	return page(data, err, EventFrom)
}

func (f *Fathom) Event(ctx context.Context, eventID, siteID string) (Event, error) {
	data, err := f.Get(ctx, "sites/"+f.site(siteID)+"/events/"+url.PathEscape(eventID), nil)
	return one(data, err, EventFrom)
}

func (f *Fathom) CreateEvent(ctx context.Context, name, siteID string) (Event, error) {
	data, err := f.Post(ctx, "sites/"+f.site(siteID)+"/events", url.Values{"name": {name}})
	return one(data, err, EventFrom)
}

func (f *Fathom) UpdateEvent(ctx context.Context, eventID, name, siteID string) (Event, error) {
	data, err := f.Post(ctx, "sites/"+f.site(siteID)+"/events/"+url.PathEscape(eventID), url.Values{"name": {name}})
	return one(data, err, EventFrom)
}

func (f *Fathom) DeleteEvent(ctx context.Context, eventID, siteID string) (map[string]any, error) {
	return f.Delete(ctx, "sites/"+f.site(siteID)+"/events/"+url.PathEscape(eventID))
}

func (f *Fathom) WipeEvent(ctx context.Context, eventID, siteID string) (map[string]any, error) {
	return f.Delete(ctx, "sites/"+f.site(siteID)+"/events/"+url.PathEscape(eventID)+"/data")
}

func (f *Fathom) Milestones(ctx context.Context, siteID string, cursor Cursor) (Page[Milestone], error) {
	data, err := f.Get(ctx, "sites/"+f.site(siteID)+"/milestones", cursor.query())
	return page(data, err, MilestoneFrom)
}

func (f *Fathom) Milestone(ctx context.Context, milestoneID, siteID string) (Milestone, error) {
	data, err := f.Get(ctx, "sites/"+f.site(siteID)+"/milestones/"+url.PathEscape(milestoneID), nil)
	return one(data, err, MilestoneFrom)
}

// CreateMilestone creates a milestone; milestoneDate "" = none.
func (f *Fathom) CreateMilestone(ctx context.Context, name, milestoneDate, siteID string) (Milestone, error) {
	form := url.Values{"name": {name}}
	if milestoneDate != "" {
		form.Set("milestone_date", milestoneDate)
	}
	data, err := f.Post(ctx, "sites/"+f.site(siteID)+"/milestones", form)
	return one(data, err, MilestoneFrom)
}

// UpdateMilestone changes the non-empty fields.
func (f *Fathom) UpdateMilestone(ctx context.Context, milestoneID, name, milestoneDate, siteID string) (Milestone, error) {
	form := url.Values{}
	if name != "" {
		form.Set("name", name)
	}
	if milestoneDate != "" {
		form.Set("milestone_date", milestoneDate)
	}
	data, err := f.Post(ctx, "sites/"+f.site(siteID)+"/milestones/"+url.PathEscape(milestoneID), form)
	return one(data, err, MilestoneFrom)
}

func (f *Fathom) DeleteMilestone(ctx context.Context, milestoneID, siteID string) (map[string]any, error) {
	return f.Delete(ctx, "sites/"+f.site(siteID)+"/milestones/"+url.PathEscape(milestoneID))
}

// Aggregate runs an aggregation: the rows as returned by Fathom.
func (f *Fathom) Aggregate(ctx context.Context, query *AggregationQuery) ([]map[string]any, error) {
	data, err := f.Get(ctx, "aggregations", query.Query(f.settings))
	if err != nil {
		return nil, err
	}
	items, _ := data.([]any)
	rows := make([]map[string]any, 0, len(items))
	for _, item := range items {
		rows = append(rows, object(item))
	}
	return rows, nil
}

// Query returns a new pageview [AggregationQuery].
func (f *Fathom) Query() *AggregationQuery { return Pageviews() }

// QueryEvents returns a new event [AggregationQuery].
func (f *Fathom) QueryEvents() *AggregationQuery { return Events() }

// CurrentVisitors returns the current visitors of a site ("" = the default site).
func (f *Fathom) CurrentVisitors(ctx context.Context, siteID string, detailed bool) (CurrentVisitors, error) {
	detail := "0"
	if detailed {
		detail = "1"
	}
	response, err := f.Get(ctx, "current_visitors", url.Values{"site_id": {cmp.Or(siteID, f.settings.SiteID)}, "detailed": {detail}})
	if err != nil {
		return CurrentVisitors{}, err
	}
	data := object(response)
	total, _ := data["total"].(float64)
	content, _ := data["content"].([]any)
	referrers, _ := data["referrers"].([]any)
	return CurrentVisitors{Total: int64(total), Content: content, Referrers: referrers}, nil
}
