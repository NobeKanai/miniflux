// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model // import "miniflux.app/v2/internal/model"

import (
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"time"

	"miniflux.app/v2/internal/config"
)

// FeedEntryFrequencyCounts holds recent entry counts used by the entry_frequency scheduler.
type FeedEntryFrequencyCounts struct {
	Count1Day   int
	Count14Days int
	Count90Days int
}

// AddEntries increments the 1-day, 14-day, and 90-day counts for newly ingested entries whose
// publication timestamps fall within each window (ignoring future-dated entries).
func (c *FeedEntryFrequencyCounts) AddEntries(entries Entries, now time.Time) {
	cutoff1 := now.Add(-time.Duration(entryFreqImmediateWindowDays) * 24 * time.Hour)
	cutoff14 := now.Add(-time.Duration(entryFreqShortWindowDays) * 24 * time.Hour)
	cutoff90 := now.Add(-time.Duration(entryFreqLongWindowDays) * 24 * time.Hour)

	for _, entry := range entries {
		if entry == nil || entry.Date.After(now) {
			continue
		}
		if !entry.Date.Before(cutoff90) {
			c.Count90Days++
			if !entry.Date.Before(cutoff14) {
				c.Count14Days++
				if !entry.Date.Before(cutoff1) {
					c.Count1Day++
				}
			}
		}
	}
}

// List of supported schedulers.
const (
	SchedulerRoundRobin     = "round_robin"
	SchedulerEntryFrequency = "entry_frequency"
	// Default settings for the feed query builder
	DefaultFeedSorting          = "parsing_error_count"
	DefaultFeedSortingDirection = "desc"
)

// Feed represents a feed in the application.
type Feed struct {
	ID                          int64     `json:"id"`
	UserID                      int64     `json:"user_id"`
	FeedURL                     string    `json:"feed_url"`
	SiteURL                     string    `json:"site_url"`
	Title                       string    `json:"title"`
	Description                 string    `json:"description"`
	Language                    string    `json:"language"`
	CheckedAt                   time.Time `json:"checked_at"`
	NextCheckAt                 time.Time `json:"next_check_at"`
	EtagHeader                  string    `json:"etag_header"`
	LastModifiedHeader          string    `json:"last_modified_header"`
	ParsingErrorMsg             string    `json:"parsing_error_message"`
	ParsingErrorCount           int       `json:"parsing_error_count"`
	ScraperRules                string    `json:"scraper_rules"`
	RewriteRules                string    `json:"rewrite_rules"`
	BlocklistRules              string    `json:"blocklist_rules"`
	KeeplistRules               string    `json:"keeplist_rules"`
	BlockFilterEntryRules       string    `json:"block_filter_entry_rules"`
	KeepFilterEntryRules        string    `json:"keep_filter_entry_rules"`
	UrlRewriteRules             string    `json:"urlrewrite_rules"`
	UserAgent                   string    `json:"user_agent"`
	Cookie                      string    `json:"cookie"`
	Username                    string    `json:"username"`
	Password                    string    `json:"password"`
	Disabled                    bool      `json:"disabled"`
	NoMediaPlayer               bool      `json:"no_media_player"`
	IgnoreHTTPCache             bool      `json:"ignore_http_cache"`
	AllowSelfSignedCertificates bool      `json:"allow_self_signed_certificates"`
	FetchViaProxy               bool      `json:"fetch_via_proxy"`
	HideGlobally                bool      `json:"hide_globally"`
	DisableHTTP2                bool      `json:"disable_http2"`
	PushoverEnabled             bool      `json:"pushover_enabled"`
	NtfyEnabled                 bool      `json:"ntfy_enabled"`
	Crawler                     bool      `json:"crawler"`
	IgnoreEntryUpdates          bool      `json:"ignore_entry_updates"`
	AppriseServiceURLs          string    `json:"apprise_service_urls"`
	WebhookURL                  string    `json:"webhook_url"`
	NtfyPriority                int       `json:"ntfy_priority"`
	NtfyTopic                   string    `json:"ntfy_topic"`
	GotifyEnabled               bool      `json:"gotify_enabled"`
	GotifyToken                 string    `json:"gotify_token"`
	PushoverPriority            int       `json:"pushover_priority"`
	ProxyURL                    string    `json:"proxy_url"`

	// Non-persisted attributes
	Category *Category `json:"category,omitempty"`
	Icon     *FeedIcon `json:"icon"`
	Entries  Entries   `json:"entries,omitempty"`

	// Internal attributes (not exposed in the API and not persisted in the database)
	TTL                    time.Duration `json:"-"`
	IconURL                string        `json:"-"`
	UnreadCount            int           `json:"-"`
	ReadCount              int           `json:"-"`
	NumberOfVisibleEntries int           `json:"-"`
}

type FeedCounters struct {
	ReadCounters   map[int64]int `json:"reads"`
	UnreadCounters map[int64]int `json:"unreads"`
}

func (f *Feed) String() string {
	return fmt.Sprintf("ID=%d, UserID=%d, FeedURL=%s, SiteURL=%s, Title=%s, Category={%s}",
		f.ID,
		f.UserID,
		f.FeedURL,
		f.SiteURL,
		f.Title,
		f.Category,
	)
}

// WithCategoryID initializes the category attribute of the feed.
func (f *Feed) WithCategoryID(categoryID int64) {
	f.Category = &Category{ID: categoryID}
}

// WithTranslatedErrorMessage adds a new error message and increment the error counter.
func (f *Feed) WithTranslatedErrorMessage(message string) {
	f.ParsingErrorCount++
	f.ParsingErrorMsg = message
}

// ResetErrorCounter removes all previous errors.
func (f *Feed) ResetErrorCounter() {
	f.ParsingErrorCount = 0
	f.ParsingErrorMsg = ""
}

// CheckedNow set attribute values when the feed is refreshed.
func (f *Feed) CheckedNow() {
	f.CheckedAt = time.Now()

	if f.SiteURL == "" {
		f.SiteURL = f.FeedURL
	}
}

// Empirical Bayes Gamma-Poisson prior and Sia et al. (IEEE TKDE 2007)
// square-root allocation constants for the entry_frequency scheduler.
const (
	entryFreqPriorAlpha          = 0.05 // Weak pseudo-count of entries
	entryFreqPriorBetaDays       = 1.0  // Pseudo-observation window in days
	entryFreqImmediateWindowDays = 1.0
	entryFreqShortWindowDays     = 14.0
	entryFreqLongWindowDays      = 90.0
	entryFreqSqrtScaleHours      = 1.2 // Target mean interval at 1 entry/day (~72 min)
	entryFreqJitterMinFactor     = 0.5 // Floyd & Jacobson (ToN 1994) uniform jitter [0.5T, 1.5T]
	entryFreqJitterSpreadRange   = 1.0
)

// estimateDailyEntryRate returns the Empirical Bayes posterior mean daily publishing rate
// taking the maximum across the 1-day (burst/new-high-volume), 14-day (short-term), and
// 90-day (long-horizon) estimators.
func estimateDailyEntryRate(counts FeedEntryFrequencyCounts) float64 {
	count1 := max(0, counts.Count1Day)
	count14 := max(count1, counts.Count14Days)
	count90 := max(count14, counts.Count90Days)

	rate1 := (entryFreqPriorAlpha + float64(count1)) / (entryFreqPriorBetaDays + entryFreqImmediateWindowDays)
	rate14 := (entryFreqPriorAlpha + float64(count14)) / (entryFreqPriorBetaDays + entryFreqShortWindowDays)
	rate90 := (entryFreqPriorAlpha + float64(count90)) / (entryFreqPriorBetaDays + entryFreqLongWindowDays)
	return max(rate1, rate14, rate90)
}

// calculateEntryFrequencyBaseInterval computes the unjittered target interval using the
// Sia et al. (IEEE TKDE 2007) square-root allocation law clamped to [minInterval, maxInterval].
func calculateEntryFrequencyBaseInterval(counts FeedEntryFrequencyCounts, factor int, minInterval, maxInterval time.Duration) time.Duration {
	if factor < 1 {
		factor = 1
	}

	dailyRate := estimateDailyEntryRate(counts)
	targetHours := entryFreqSqrtScaleHours / math.Sqrt(dailyRate*float64(factor))
	interval := time.Duration(targetHours * float64(time.Hour))
	interval = min(interval, maxInterval)
	interval = max(interval, minInterval)
	return interval
}

// ScheduleNextCheck sets "next_check_at" of a feed based on the scheduler selected from the configuration.
func (f *Feed) ScheduleNextCheck(counts FeedEntryFrequencyCounts, refreshDelay time.Duration) time.Duration {
	return f.scheduleNextCheck(counts, refreshDelay, rand.Float64)
}

func (f *Feed) scheduleNextCheck(counts FeedEntryFrequencyCounts, refreshDelay time.Duration, randFloat func() float64) time.Duration {
	if config.Opts.PollingScheduler() == SchedulerEntryFrequency {
		minInterval := config.Opts.SchedulerEntryFrequencyMinInterval()
		maxInterval := config.Opts.SchedulerEntryFrequencyMaxInterval()

		interval := calculateEntryFrequencyBaseInterval(
			counts,
			config.Opts.SchedulerEntryFrequencyFactor(),
			minInterval,
			maxInterval,
		)

		// Respect RSS TTL, Retry-After, Cache-Control, and Expires hints (bounded by maxInterval).
		clampedRefreshDelay := min(max(refreshDelay, 0), maxInterval)
		interval = max(interval, clampedRefreshDelay)
		interval = min(interval, maxInterval)

		// Apply Floyd & Jacobson (1994) uniform multiplicative jitter [0.5T, 1.5T] to prevent
		// phase-locking across feeds with similar update patterns, while never violating
		// minInterval or an explicit server refreshDelay.
		u := min(max(randFloat(), 0.0), 1.0)
		jitterFactor := entryFreqJitterMinFactor + u*entryFreqJitterSpreadRange
		jittered := time.Duration(float64(interval) * jitterFactor)
		floor := max(minInterval, clampedRefreshDelay)
		interval = max(jittered, floor)

		f.NextCheckAt = time.Now().Add(interval)
		return interval
	}

	// Default round_robin scheduler.
	interval := config.Opts.SchedulerRoundRobinMinInterval()
	interval = max(interval, refreshDelay)
	interval = min(interval, config.Opts.SchedulerRoundRobinMaxInterval())

	f.NextCheckAt = time.Now().Add(interval)
	return interval
}

// FeedCreationRequest represents the request to create a feed.
type FeedCreationRequest struct {
	FeedURL                     string `json:"feed_url"`
	CategoryID                  int64  `json:"category_id"`
	UserAgent                   string `json:"user_agent"`
	Cookie                      string `json:"cookie"`
	Username                    string `json:"username"`
	Password                    string `json:"password"`
	Crawler                     bool   `json:"crawler"`
	IgnoreEntryUpdates          bool   `json:"ignore_entry_updates"`
	Disabled                    bool   `json:"disabled"`
	NoMediaPlayer               bool   `json:"no_media_player"`
	IgnoreHTTPCache             bool   `json:"ignore_http_cache"`
	AllowSelfSignedCertificates bool   `json:"allow_self_signed_certificates"`
	FetchViaProxy               bool   `json:"fetch_via_proxy"`
	HideGlobally                bool   `json:"hide_globally"`
	DisableHTTP2                bool   `json:"disable_http2"`
	ScraperRules                string `json:"scraper_rules"`
	RewriteRules                string `json:"rewrite_rules"`
	BlocklistRules              string `json:"blocklist_rules"`
	KeeplistRules               string `json:"keeplist_rules"`
	BlockFilterEntryRules       string `json:"block_filter_entry_rules"`
	KeepFilterEntryRules        string `json:"keep_filter_entry_rules"`
	UrlRewriteRules             string `json:"urlrewrite_rules"`
	ProxyURL                    string `json:"proxy_url"`
}

type FeedCreationRequestFromSubscriptionDiscovery struct {
	Content      io.ReadSeeker
	ETag         string
	LastModified string

	FeedCreationRequest
}

// FeedModificationRequest represents the request to update a feed.
type FeedModificationRequest struct {
	FeedURL                     *string `json:"feed_url"`
	SiteURL                     *string `json:"site_url"`
	Title                       *string `json:"title"`
	Description                 *string `json:"description"`
	ScraperRules                *string `json:"scraper_rules"`
	RewriteRules                *string `json:"rewrite_rules"`
	BlocklistRules              *string `json:"blocklist_rules"`
	UrlRewriteRules             *string `json:"urlrewrite_rules"`
	KeeplistRules               *string `json:"keeplist_rules"`
	BlockFilterEntryRules       *string `json:"block_filter_entry_rules"`
	KeepFilterEntryRules        *string `json:"keep_filter_entry_rules"`
	Crawler                     *bool   `json:"crawler"`
	IgnoreEntryUpdates          *bool   `json:"ignore_entry_updates"`
	UserAgent                   *string `json:"user_agent"`
	Cookie                      *string `json:"cookie"`
	Username                    *string `json:"username"`
	Password                    *string `json:"password"`
	CategoryID                  *int64  `json:"category_id"`
	Disabled                    *bool   `json:"disabled"`
	NoMediaPlayer               *bool   `json:"no_media_player"`
	IgnoreHTTPCache             *bool   `json:"ignore_http_cache"`
	AllowSelfSignedCertificates *bool   `json:"allow_self_signed_certificates"`
	FetchViaProxy               *bool   `json:"fetch_via_proxy"`
	HideGlobally                *bool   `json:"hide_globally"`
	DisableHTTP2                *bool   `json:"disable_http2"`
	ProxyURL                    *string `json:"proxy_url"`
}

// Patch updates a feed with modified values.
func (f *FeedModificationRequest) Patch(feed *Feed) {
	if f.FeedURL != nil && *f.FeedURL != "" {
		feed.FeedURL = *f.FeedURL
	}

	if f.SiteURL != nil && *f.SiteURL != "" {
		feed.SiteURL = *f.SiteURL
	}

	if f.Title != nil && *f.Title != "" {
		feed.Title = *f.Title
	}

	if f.Description != nil && *f.Description != "" {
		feed.Description = *f.Description
	}

	if f.ScraperRules != nil {
		feed.ScraperRules = *f.ScraperRules
	}

	if f.RewriteRules != nil {
		feed.RewriteRules = *f.RewriteRules
	}

	if f.UrlRewriteRules != nil {
		feed.UrlRewriteRules = *f.UrlRewriteRules
	}

	if f.KeeplistRules != nil {
		feed.KeeplistRules = *f.KeeplistRules
	}

	if f.BlocklistRules != nil {
		feed.BlocklistRules = *f.BlocklistRules
	}

	if f.BlockFilterEntryRules != nil {
		feed.BlockFilterEntryRules = *f.BlockFilterEntryRules
	}

	if f.KeepFilterEntryRules != nil {
		feed.KeepFilterEntryRules = *f.KeepFilterEntryRules
	}

	if f.Crawler != nil {
		feed.Crawler = *f.Crawler
	}

	if f.IgnoreEntryUpdates != nil {
		feed.IgnoreEntryUpdates = *f.IgnoreEntryUpdates
	}

	if f.UserAgent != nil {
		feed.UserAgent = *f.UserAgent
	}

	if f.Cookie != nil {
		feed.Cookie = *f.Cookie
	}

	if f.Username != nil {
		feed.Username = *f.Username
	}

	if f.Password != nil {
		feed.Password = *f.Password
	}

	if f.CategoryID != nil && *f.CategoryID > 0 {
		feed.Category.ID = *f.CategoryID
	}

	if f.Disabled != nil {
		feed.Disabled = *f.Disabled
	}

	if f.NoMediaPlayer != nil {
		feed.NoMediaPlayer = *f.NoMediaPlayer
	}

	if f.IgnoreHTTPCache != nil {
		feed.IgnoreHTTPCache = *f.IgnoreHTTPCache
	}

	if f.AllowSelfSignedCertificates != nil {
		feed.AllowSelfSignedCertificates = *f.AllowSelfSignedCertificates
	}

	if f.FetchViaProxy != nil {
		feed.FetchViaProxy = *f.FetchViaProxy
	}

	if f.HideGlobally != nil {
		feed.HideGlobally = *f.HideGlobally
	}

	if f.DisableHTTP2 != nil {
		feed.DisableHTTP2 = *f.DisableHTTP2
	}

	if f.ProxyURL != nil {
		feed.ProxyURL = *f.ProxyURL
	}
}

// Feeds is a list of feed
type Feeds []*Feed
