// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model // import "miniflux.app/v2/internal/model"

import (
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"time"

	"miniflux.app/v2/internal/config"
)

const (
	noRefreshDelay = 0
)

var (
	largeEntryCounts = FeedEntryFrequencyCounts{Count1Day: 1440, Count14Days: 20160, Count90Days: 129600}
	zeroEntryCounts  = FeedEntryFrequencyCounts{}
)

func fixedRand(v float64) func() float64 {
	return func() float64 { return v }
}

func TestFeedCategorySetter(t *testing.T) {
	feed := &Feed{}
	feed.WithCategoryID(int64(123))

	if feed.Category == nil {
		t.Fatal(`The category field should not be null`)
	}

	if feed.Category.ID != int64(123) {
		t.Error(`The category ID must be set`)
	}
}

func TestFeedErrorCounter(t *testing.T) {
	feed := &Feed{}
	feed.WithTranslatedErrorMessage("Some Error")

	if feed.ParsingErrorMsg != "Some Error" {
		t.Error(`The error message must be set`)
	}

	if feed.ParsingErrorCount != 1 {
		t.Error(`The error counter must be set to 1`)
	}

	feed.ResetErrorCounter()

	if feed.ParsingErrorMsg != "" {
		t.Error(`The error message must be removed`)
	}

	if feed.ParsingErrorCount != 0 {
		t.Error(`The error counter must be set to 0`)
	}
}

func TestFeedCheckedNow(t *testing.T) {
	feed := &Feed{}
	feed.FeedURL = "https://example.org/feed"
	feed.CheckedNow()

	if feed.SiteURL != feed.FeedURL {
		t.Error(`The site URL must not be empty`)
	}

	if feed.CheckedAt.IsZero() {
		t.Error(`The checked date must be set`)
	}
}

func checkTargetInterval(t *testing.T, feed *Feed, targetInterval time.Duration, timeBefore time.Time, message string) {
	t.Helper()
	if feed.NextCheckAt.Before(timeBefore.Add(targetInterval)) {
		t.Errorf(`The next_check_at should be after timeBefore + %s`, message)
	}
	if feed.NextCheckAt.After(time.Now().Add(targetInterval)) {
		t.Errorf(`The next_check_at should be before now + %s`, message)
	}
}

func TestFeedScheduleNextCheckRoundRobinDefault(t *testing.T) {
	os.Clearenv()

	var err error
	parser := config.NewConfigParser()
	config.Opts, err = parser.ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf(`Parsing failure: %v`, err)
	}

	timeBefore := time.Now()
	feed := &Feed{}
	feed.ScheduleNextCheck(zeroEntryCounts, noRefreshDelay)

	if feed.NextCheckAt.IsZero() {
		t.Error(`The next_check_at must be set`)
	}

	targetInterval := config.Opts.SchedulerRoundRobinMinInterval()
	checkTargetInterval(t, feed, targetInterval, timeBefore, "TestFeedScheduleNextCheckRoundRobinDefault")
}

func TestFeedScheduleNextCheckRoundRobinWithRefreshDelayAboveMinInterval(t *testing.T) {
	os.Clearenv()

	var err error
	parser := config.NewConfigParser()
	config.Opts, err = parser.ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf(`Parsing failure: %v`, err)
	}

	timeBefore := time.Now()
	feed := &Feed{}

	feed.ScheduleNextCheck(zeroEntryCounts, config.Opts.SchedulerRoundRobinMinInterval()+30)

	if feed.NextCheckAt.IsZero() {
		t.Error(`The next_check_at must be set`)
	}

	expectedInterval := config.Opts.SchedulerRoundRobinMinInterval() + 30
	checkTargetInterval(t, feed, expectedInterval, timeBefore, "TestFeedScheduleNextCheckRoundRobinWithRefreshDelayAboveMinInterval")
}

func TestFeedScheduleNextCheckRoundRobinWithRefreshDelayBelowMinInterval(t *testing.T) {
	os.Clearenv()

	var err error
	parser := config.NewConfigParser()
	config.Opts, err = parser.ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf(`Parsing failure: %v`, err)
	}

	timeBefore := time.Now()
	feed := &Feed{}

	feed.ScheduleNextCheck(zeroEntryCounts, config.Opts.SchedulerRoundRobinMinInterval()-30)

	if feed.NextCheckAt.IsZero() {
		t.Error(`The next_check_at must be set`)
	}

	expectedInterval := config.Opts.SchedulerRoundRobinMinInterval()
	checkTargetInterval(t, feed, expectedInterval, timeBefore, "TestFeedScheduleNextCheckRoundRobinWithRefreshDelayBelowMinInterval")
}

func TestFeedScheduleNextCheckRoundRobinWithRefreshDelayAboveMaxInterval(t *testing.T) {
	os.Clearenv()

	var err error
	parser := config.NewConfigParser()
	config.Opts, err = parser.ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf(`Parsing failure: %v`, err)
	}

	timeBefore := time.Now()
	feed := &Feed{}

	feed.ScheduleNextCheck(zeroEntryCounts, config.Opts.SchedulerRoundRobinMaxInterval()+30)

	if feed.NextCheckAt.IsZero() {
		t.Error(`The next_check_at must be set`)
	}

	expectedInterval := config.Opts.SchedulerRoundRobinMaxInterval()
	checkTargetInterval(t, feed, expectedInterval, timeBefore, "TestFeedScheduleNextCheckRoundRobinWithRefreshDelayAboveMaxInterval")
}

func TestFeedScheduleNextCheckRoundRobinMinInterval(t *testing.T) {
	minInterval := 1
	os.Clearenv()
	os.Setenv("POLLING_SCHEDULER", "round_robin")
	os.Setenv("SCHEDULER_ROUND_ROBIN_MIN_INTERVAL", strconv.Itoa(minInterval))

	var err error
	parser := config.NewConfigParser()
	config.Opts, err = parser.ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf(`Parsing failure: %v`, err)
	}

	timeBefore := time.Now()
	feed := &Feed{}
	feed.ScheduleNextCheck(zeroEntryCounts, noRefreshDelay)

	if feed.NextCheckAt.IsZero() {
		t.Error(`The next_check_at must be set`)
	}

	expectedInterval := time.Duration(minInterval) * time.Minute
	checkTargetInterval(t, feed, expectedInterval, timeBefore, "TestFeedScheduleNextCheckRoundRobinMinInterval")
}

func TestFeedEntryFrequencyCountsAddEntries(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	counts := FeedEntryFrequencyCounts{Count1Day: 1, Count14Days: 2, Count90Days: 5}

	entries := Entries{
		nil,
		{Date: now.Add(2 * time.Hour)},        // future-dated -> ignored
		{Date: now.Add(-1 * time.Hour)},       // within 1d -> all three
		{Date: now.Add(-24 * time.Hour)},      // exact 1d boundary -> all three
		{Date: now.Add(-25 * time.Hour)},      // 25h old -> 14d & 90d only
		{Date: now.Add(-14 * 24 * time.Hour)}, // exact 14d boundary -> 14d & 90d only
		{Date: now.Add(-15 * 24 * time.Hour)}, // 15d old (e.g. delayed like-threshold tweet) -> 90d only
		{Date: now.Add(-90 * 24 * time.Hour)}, // exact 90d boundary -> 90d only
		{Date: now.Add(-91 * 24 * time.Hour)}, // older than 90d -> ignored
	}

	counts.AddEntries(entries, now)

	if counts.Count1Day != 3 {
		t.Fatalf("Expected Count1Day=3, got %d", counts.Count1Day)
	}
	if counts.Count14Days != 6 {
		t.Fatalf("Expected Count14Days=6, got %d", counts.Count14Days)
	}
	if counts.Count90Days != 11 {
		t.Fatalf("Expected Count90Days=11, got %d", counts.Count90Days)
	}
}

func TestEstimateDailyEntryRate(t *testing.T) {
	const eps = 1e-9

	t.Run("zero counts uses Bayesian prior", func(t *testing.T) {
		got := estimateDailyEntryRate(zeroEntryCounts)
		want := entryFreqPriorAlpha / (entryFreqPriorBetaDays + entryFreqImmediateWindowDays)
		if math.Abs(got-want) > eps {
			t.Fatalf("got %.9f, want %.9f", got, want)
		}
	})

	t.Run("sanitizes negative or inconsistent counts", func(t *testing.T) {
		gotNeg := estimateDailyEntryRate(FeedEntryFrequencyCounts{Count1Day: -3, Count14Days: -5, Count90Days: -10})
		wantZero := estimateDailyEntryRate(zeroEntryCounts)
		if math.Abs(gotNeg-wantZero) > eps {
			t.Fatalf("negative counts: got %.9f, want %.9f", gotNeg, wantZero)
		}

		// Count1Day > Count14Days > Count90Days should sanitize monotonically.
		gotInconsistent := estimateDailyEntryRate(FeedEntryFrequencyCounts{Count1Day: 10, Count14Days: 5, Count90Days: 2})
		wantConsistent := estimateDailyEntryRate(FeedEntryFrequencyCounts{Count1Day: 10, Count14Days: 10, Count90Days: 10})
		if math.Abs(gotInconsistent-wantConsistent) > eps {
			t.Fatalf("inconsistent counts: got %.9f, want %.9f", gotInconsistent, wantConsistent)
		}
	})

	t.Run("handles brand-new or bursty high-volume feed (60 posts in 19h) via 1-day window", func(t *testing.T) {
		rate := estimateDailyEntryRate(FeedEntryFrequencyCounts{Count1Day: 60, Count14Days: 60, Count90Days: 60})
		want1 := (entryFreqPriorAlpha + 60.0) / (entryFreqPriorBetaDays + entryFreqImmediateWindowDays)
		if math.Abs(rate-want1) > eps {
			t.Fatalf("got %.9f, want 1-day rate %.9f", rate, want1)
		}
	})

	t.Run("reacts rapidly to recent 14-day burst on previously quiet feed", func(t *testing.T) {
		rate := estimateDailyEntryRate(FeedEntryFrequencyCounts{Count1Day: 0, Count14Days: 14, Count90Days: 14})
		want14 := (entryFreqPriorAlpha + 14.0) / (entryFreqPriorBetaDays + entryFreqShortWindowDays)
		if math.Abs(rate-want14) > eps {
			t.Fatalf("got %.9f, want 14-day rate %.9f", rate, want14)
		}
	})

	t.Run("retains 90-day rate when feed has delayed or temporarily quiet 14-day window", func(t *testing.T) {
		// 30 posts in the past 90 days, 0 in the last 14 days (e.g., delayed-appearance or biweekly gap).
		rate := estimateDailyEntryRate(FeedEntryFrequencyCounts{Count1Day: 0, Count14Days: 0, Count90Days: 30})
		want90 := (entryFreqPriorAlpha + 30.0) / (entryFreqPriorBetaDays + entryFreqLongWindowDays)
		if math.Abs(rate-want90) > eps {
			t.Fatalf("got %.9f, want 90-day rate %.9f", rate, want90)
		}
	})
}

func TestCalculateEntryFrequencyBaseIntervalMonotonicAndSquareRoot(t *testing.T) {
	minInterval := 15 * time.Minute
	maxInterval := 240 * time.Minute

	scenarios := []struct {
		name   string
		counts FeedEntryFrequencyCounts
	}{
		{"60 in 19h (new high-volume feed)", FeedEntryFrequencyCounts{Count1Day: 60, Count14Days: 60, Count90Days: 60}},
		{"25/day steady", FeedEntryFrequencyCounts{Count1Day: 25, Count14Days: 350, Count90Days: 2250}},
		{"10/day steady", FeedEntryFrequencyCounts{Count1Day: 10, Count14Days: 140, Count90Days: 900}},
		{"3/day steady", FeedEntryFrequencyCounts{Count1Day: 3, Count14Days: 42, Count90Days: 270}},
		{"1/day steady", FeedEntryFrequencyCounts{Count1Day: 1, Count14Days: 14, Count90Days: 90}},
		{"2/week steady", FeedEntryFrequencyCounts{Count1Day: 0, Count14Days: 4, Count90Days: 26}},
		{"1/week steady", FeedEntryFrequencyCounts{Count1Day: 0, Count14Days: 2, Count90Days: 13}},
		{"1/month steady", FeedEntryFrequencyCounts{Count1Day: 0, Count14Days: 0, Count90Days: 3}},
		{"0/90d silent", zeroEntryCounts},
	}

	var prev time.Duration
	for i, s := range scenarios {
		interval := calculateEntryFrequencyBaseInterval(s.counts, 1, minInterval, maxInterval)
		if interval < minInterval || interval > maxInterval {
			t.Fatalf("%s: interval %v outside [%v, %v]", s.name, interval, minInterval, maxInterval)
		}
		if i > 0 && interval < prev {
			t.Fatalf("expected non-decreasing intervals as frequency drops: %s (%v) < %s (%v)",
				s.name, interval, scenarios[i-1].name, prev)
		}
		prev = interval
	}

	// Regression check: 60 posts in 19h must hit minInterval (15m), not ~42m-60m.
	burst60 := calculateEntryFrequencyBaseInterval(
		FeedEntryFrequencyCounts{Count1Day: 60, Count14Days: 60, Count90Days: 60},
		1,
		minInterval,
		maxInterval,
	)
	if burst60 != minInterval {
		t.Fatalf("expected 60 posts in 19h to clamp to minInterval %v, got %v", minInterval, burst60)
	}

	// Verify Sia et al. square-root scaling: factor=4 should halve base interval relative to factor=1.
	dailyCounts := FeedEntryFrequencyCounts{Count1Day: 1, Count14Days: 14, Count90Days: 90}
	t1 := calculateEntryFrequencyBaseInterval(dailyCounts, 1, minInterval, maxInterval)
	t4 := calculateEntryFrequencyBaseInterval(dailyCounts, 4, minInterval, maxInterval)
	ratio := float64(t1) / float64(t4)
	if math.Abs(ratio-2.0) > 1e-6 {
		t.Fatalf("expected factor=4 to halve base interval (ratio=2.0), got %.6f (t1=%v, t4=%v)", ratio, t1, t4)
	}

	// Verify sparse (1-2/month) and 3-month silent feeds clamp to maxInterval (4h).
	for _, sparse := range []FeedEntryFrequencyCounts{
		{Count1Day: 0, Count14Days: 0, Count90Days: 3},
		{Count1Day: 0, Count14Days: 0, Count90Days: 1},
		zeroEntryCounts,
	} {
		got := calculateEntryFrequencyBaseInterval(sparse, 1, minInterval, maxInterval)
		if got != maxInterval {
			t.Fatalf("expected sparse/silent feed %+v to clamp to maxInterval %v, got %v", sparse, maxInterval, got)
		}
	}
}

func TestFeedScheduleNextCheckEntryFrequencyBoundsAndJitter(t *testing.T) {
	os.Clearenv()
	os.Setenv("POLLING_SCHEDULER", "entry_frequency")
	os.Setenv("SCHEDULER_ENTRY_FREQUENCY_MIN_INTERVAL", "15")
	os.Setenv("SCHEDULER_ENTRY_FREQUENCY_MAX_INTERVAL", "240")

	var err error
	parser := config.NewConfigParser()
	config.Opts, err = parser.ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf(`Parsing failure: %v`, err)
	}

	minInterval := 15 * time.Minute
	maxInterval := 240 * time.Minute

	t.Run("dormant feed spans [0.5*max, 1.5*max] without pile-up at max", func(t *testing.T) {
		feed := &Feed{}
		low := feed.scheduleNextCheck(zeroEntryCounts, noRefreshDelay, fixedRand(0.0))
		mid := feed.scheduleNextCheck(zeroEntryCounts, noRefreshDelay, fixedRand(0.5))
		high := feed.scheduleNextCheck(zeroEntryCounts, noRefreshDelay, fixedRand(1.0))

		if low != maxInterval/2 {
			t.Fatalf("expected lower jitter bound %v, got %v", maxInterval/2, low)
		}
		if mid != maxInterval {
			t.Fatalf("expected midpoint %v, got %v", maxInterval, mid)
		}
		if high != (maxInterval*3)/2 {
			t.Fatalf("expected upper jitter bound %v, got %v", (maxInterval*3)/2, high)
		}
	})

	t.Run("high volume feed never drops below minInterval under downward jitter", func(t *testing.T) {
		feed := &Feed{}
		low := feed.scheduleNextCheck(largeEntryCounts, noRefreshDelay, fixedRand(0.0))
		mid := feed.scheduleNextCheck(largeEntryCounts, noRefreshDelay, fixedRand(0.5))
		high := feed.scheduleNextCheck(largeEntryCounts, noRefreshDelay, fixedRand(1.0))

		if low != minInterval {
			t.Fatalf("expected lower bound clamped at minInterval %v, got %v", minInterval, low)
		}
		if mid != minInterval {
			t.Fatalf("expected midpoint %v, got %v", minInterval, mid)
		}
		if high != (minInterval*3)/2 {
			t.Fatalf("expected upper bound %v, got %v", (minInterval*3)/2, high)
		}
	})

	t.Run("refreshDelay (TTL/Retry-After) is never violated by downward jitter", func(t *testing.T) {
		feed := &Feed{}
		refreshDelay := 90 * time.Minute

		low := feed.scheduleNextCheck(largeEntryCounts, refreshDelay, fixedRand(0.0))
		mid := feed.scheduleNextCheck(largeEntryCounts, refreshDelay, fixedRand(0.5))
		high := feed.scheduleNextCheck(largeEntryCounts, refreshDelay, fixedRand(1.0))

		if low != refreshDelay {
			t.Fatalf("expected downward jitter to respect refreshDelay floor %v, got %v", refreshDelay, low)
		}
		if mid != refreshDelay {
			t.Fatalf("expected midpoint %v, got %v", refreshDelay, mid)
		}
		if high != (refreshDelay*3)/2 {
			t.Fatalf("expected upper bound %v, got %v", (refreshDelay*3)/2, high)
		}
	})

	t.Run("refreshDelay above maxInterval is bounded by maxInterval before jitter", func(t *testing.T) {
		feed := &Feed{}
		hugeDelay := 48 * time.Hour

		low := feed.scheduleNextCheck(largeEntryCounts, hugeDelay, fixedRand(0.0))
		high := feed.scheduleNextCheck(largeEntryCounts, hugeDelay, fixedRand(1.0))

		if low != maxInterval {
			t.Fatalf("expected floor clamped to maxInterval %v, got %v", maxInterval, low)
		}
		if high != (maxInterval*3)/2 {
			t.Fatalf("expected upper bound %v, got %v", (maxInterval*3)/2, high)
		}
	})

	t.Run("out-of-range random inputs clamp cleanly", func(t *testing.T) {
		feed := &Feed{}
		under := feed.scheduleNextCheck(zeroEntryCounts, noRefreshDelay, fixedRand(-5.0))
		over := feed.scheduleNextCheck(zeroEntryCounts, noRefreshDelay, fixedRand(5.0))

		if under != maxInterval/2 {
			t.Fatalf("expected negative rand clamped to 0.5x (%v), got %v", maxInterval/2, under)
		}
		if over != (maxInterval*3)/2 {
			t.Fatalf("expected >1 rand clamped to 1.5x (%v), got %v", (maxInterval*3)/2, over)
		}
	})
}

func TestFeedScheduleNextCheckEntryFrequencyJitterMeanAndDesynchronization(t *testing.T) {
	os.Clearenv()
	os.Setenv("POLLING_SCHEDULER", "entry_frequency")

	var err error
	parser := config.NewConfigParser()
	config.Opts, err = parser.ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf(`Parsing failure: %v`, err)
	}

	// Deterministic PRNG so the simulation is reproducible and never flakes.
	rng := rand.New(rand.NewPCG(42, 1337))
	maxInterval := config.Opts.SchedulerEntryFrequencyMaxInterval() // 240m default
	sparseCounts := FeedEntryFrequencyCounts{Count14Days: 0, Count90Days: 2}

	t.Run("unbiased mean equals target interval with uniform spread", func(t *testing.T) {
		const samples = 2000
		var sum time.Duration
		belowThreeHours := 0
		aboveFiveHours := 0
		feed := &Feed{}

		for range samples {
			d := feed.scheduleNextCheck(sparseCounts, noRefreshDelay, rng.Float64)
			if d < maxInterval/2 || d > (maxInterval*3)/2 {
				t.Fatalf("interval %v out of expected jitter range [%v, %v]", d, maxInterval/2, (maxInterval*3)/2)
			}
			sum += d
			if d < 3*time.Hour {
				belowThreeHours++
			}
			if d > 5*time.Hour {
				aboveFiveHours++
			}
		}

		mean := sum / samples
		diff := mean - maxInterval
		if diff < 0 {
			diff = -diff
		}
		if diff > maxInterval/20 { // within 5% of 4h
			t.Fatalf("expected sample mean near %v, got %v", maxInterval, mean)
		}
		if belowThreeHours < samples/6 || aboveFiveHours < samples/6 {
			t.Fatalf("expected uniform spread across [2h, 6h], got <3h=%d, >5h=%d out of %d",
				belowThreeHours, aboveFiveHours, samples)
		}
	})

	t.Run("120 identical same-domain feeds starting simultaneously desynchronize cleanly", func(t *testing.T) {
		const (
			numFeeds   = 120
			cycles     = 10
			bucketSize = 2 * time.Minute // matches default POLLING_FREQUENCY=2m
		)

		// All 120 feeds start synchronized at t = 0 (worst-case thundering herd).
		feedTimes := make([]time.Duration, numFeeds)
		feed := &Feed{}
		for i := range numFeeds {
			var tNow time.Duration
			for range cycles {
				tNow += feed.scheduleNextCheck(sparseCounts, noRefreshDelay, rng.Float64)
			}
			feedTimes[i] = tNow
		}

		// Measure peak concurrency per 2-minute dispatch slot across the 10th-cycle arrival times.
		buckets := make(map[int64]int)
		maxPerBucket := 0
		for _, ts := range feedTimes {
			b := int64(ts / bucketSize)
			buckets[b]++
			if buckets[b] > maxPerBucket {
				maxPerBucket = buckets[b]
			}
		}

		// Without jitter, all 120 feeds would collide in 1 single bucket (maxPerBucket == 120).
		// With Floyd-Jacobson jitter, arrivals spread over ~24+ hours (expected <1 per 2m bucket).
		if maxPerBucket > 5 {
			t.Fatalf("feeds failed to desynchronize: max %d feeds collided in a single %v slot (out of %d)",
				maxPerBucket, bucketSize, numFeeds)
		}
	})
}
