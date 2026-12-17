// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage // import "miniflux.app/v2/internal/storage"

import (
	"database/sql"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/urllib"
)

type batchBuilder struct {
	db           *sql.DB
	args         []any
	conditions   []string
	batchSize    int
	limitPerHost int
}

func (s *Storage) NewBatchBuilder() *batchBuilder {
	return &batchBuilder{
		db: s.db,
	}
}

func (b *batchBuilder) WithBatchSize(batchSize int) *batchBuilder {
	b.batchSize = batchSize
	return b
}

func (b *batchBuilder) WithUserID(userID int64) *batchBuilder {
	b.conditions = append(b.conditions, "user_id = $"+strconv.Itoa(len(b.args)+1))
	b.args = append(b.args, userID)
	return b
}

func (b *batchBuilder) WithCategoryID(categoryID int64) *batchBuilder {
	b.conditions = append(b.conditions, "category_id = $"+strconv.Itoa(len(b.args)+1))
	b.args = append(b.args, categoryID)
	return b
}

func (b *batchBuilder) WithErrorLimit(limit int) *batchBuilder {
	if limit > 0 {
		b.conditions = append(b.conditions, "parsing_error_count < $"+strconv.Itoa(len(b.args)+1))
		b.args = append(b.args, limit)
	}
	return b
}

func (b *batchBuilder) WithNextCheckExpired() *batchBuilder {
	b.conditions = append(b.conditions, "next_check_at < now()")
	return b
}

func (b *batchBuilder) WithoutDisabledFeeds() *batchBuilder {
	b.conditions = append(b.conditions, "disabled IS false")
	return b
}

func (b *batchBuilder) WithLimitPerHost(limit int) *batchBuilder {
	if limit > 0 {
		b.limitPerHost = limit
	}
	return b
}

// FetchJobs retrieves a batch of jobs based on the conditions set in the builder.
// When limitPerHost is set, it limits the number of jobs per feed hostname to prevent overwhelming a single host.
func (b *batchBuilder) FetchJobs() (model.JobList, error) {
	query := `SELECT id, user_id, feed_url FROM feeds`

	if len(b.conditions) > 0 {
		query += " WHERE " + strings.Join(b.conditions, " AND ")
	}

	query += " ORDER BY next_check_at ASC"

	if b.batchSize > 0 {
		query += " LIMIT " + strconv.Itoa(b.batchSize)
	}

	rows, err := b.db.Query(query, b.args...)
	if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch batch of jobs: %v`, err)
	}
	defer rows.Close()

	jobs := make(model.JobList, 0, b.batchSize)
	hosts := make(map[string]int)
	nbRows := 0
	nbSkippedFeeds := 0

	for rows.Next() {
		var job model.Job
		if err := rows.Scan(&job.FeedID, &job.UserID, &job.FeedURL); err != nil {
			return nil, fmt.Errorf(`store: unable to fetch job record: %v`, err)
		}

		nbRows++

		if b.limitPerHost > 0 {
			feedHostname := urllib.Domain(job.FeedURL)
			if hosts[feedHostname] >= b.limitPerHost {
				slog.Debug("Feed host limit reached for this batch",
					slog.String("feed_url", urllib.RedactedURL(job.FeedURL)),
					slog.String("feed_hostname", feedHostname),
					slog.Int("limit_per_host", b.limitPerHost),
					slog.Int("current", hosts[feedHostname]),
				)
				nbSkippedFeeds++
				continue
			}
			hosts[feedHostname]++
		}

		jobs = append(jobs, job)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(`store: error iterating on job records: %v`, err)
	}

	slog.Info("Created a batch of feeds",
		slog.Int("batch_size", b.batchSize),
		slog.Int("rows_count", nbRows),
		slog.Int("skipped_feeds_count", nbSkippedFeeds),
		slog.Int("jobs_count", len(jobs)),
	)

	return jobs, nil
}

type frequencyJob struct {
	model.Job
	weeklyFeedOneHourBeforeAndAfterCount int
	ageDays                              float64
	hoursSinceLastCheck                  float64
}

func (s *Storage) NewFrequencyBasedRandomedBatch(batchSize, errorLimit, limitPerHost int) (model.JobList, error) {
	query := `
		SELECT
			f.id,
			f.user_id,
			f.feed_url,
			(
				SELECT count(*)
				FROM entries e, now() AS n, CAST(n AS time) AS t
				WHERE e.user_id = f.user_id
					AND e.feed_id = f.id
					AND e.published_at >= (n - interval '7 days 1 hour')
					AND e.published_at <= (n - interval '23 hours')
					AND LEAST(
						ABS(EXTRACT(EPOCH FROM (e.published_at::time - t))),
						86400 - ABS(EXTRACT(EPOCH FROM (e.published_at::time - t)))
					) <= 3600
			) AS range_count,
			COALESCE(
				(
					SELECT EXTRACT(EPOCH FROM now() - e.published_at) / 86400
					FROM entries e
					WHERE e.user_id = f.user_id AND e.feed_id = f.id
					ORDER BY e.published_at ASC
					LIMIT 1
				),
				0
			) AS age,
			EXTRACT(EPOCH FROM now() - f.checked_at) / 3600 AS last_checked_at
		FROM
			feeds f
		WHERE
			f.disabled IS false
			AND f.next_check_at <= now()
			AND CASE WHEN $1 > 0 THEN f.parsing_error_count < $1 ELSE f.parsing_error_count >= 0 END
		ORDER BY
			f.checked_at ASC
	`

	allJobs, err := s.fetchFrequencyBatchRows(query, errorLimit)
	if err != nil {
		return nil, err
	}

	jobs := make(model.JobList, 0, max(0, batchSize))
	hosts := make(map[string]int)
	nbSkippedFeeds := 0

	for i := range allJobs {
		probability := feedRefreshProbability(&allJobs[i])
		if !isHit(probability) {
			continue
		}

		if limitPerHost > 0 {
			feedHostname := urllib.Domain(allJobs[i].FeedURL)
			if hosts[feedHostname] >= limitPerHost {
				slog.Debug("Feed host limit reached for this batch",
					slog.String("feed_url", urllib.RedactedURL(allJobs[i].FeedURL)),
					slog.String("feed_hostname", feedHostname),
					slog.Int("limit_per_host", limitPerHost),
					slog.Int("current", hosts[feedHostname]),
				)
				nbSkippedFeeds++
				continue
			}
			hosts[feedHostname]++
		}

		jobs = append(jobs, allJobs[i].Job)

		if batchSize > 0 && len(jobs) >= batchSize {
			break
		}
	}

	slog.Info("Created a batch of feeds",
		slog.Int("batch_size", batchSize),
		slog.Int("rows_count", len(allJobs)),
		slog.Int("skipped_feeds_count", nbSkippedFeeds),
		slog.Int("jobs_count", len(jobs)),
	)

	return jobs, nil
}

func (s *Storage) fetchFrequencyBatchRows(query string, args ...any) ([]frequencyJob, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch batch of jobs: %v`, err)
	}
	defer rows.Close()

	var jobs []frequencyJob
	for rows.Next() {
		var job frequencyJob
		if err := rows.Scan(
			&job.FeedID,
			&job.UserID,
			&job.FeedURL,
			&job.weeklyFeedOneHourBeforeAndAfterCount,
			&job.ageDays,
			&job.hoursSinceLastCheck,
		); err != nil {
			return nil, fmt.Errorf(`store: unable to fetch job: %v`, err)
		}

		jobs = append(jobs, job)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(`store: error iterating on job records: %v`, err)
	}

	return jobs, nil
}

// feedRefreshProbability calculates the feed's refresh probability based on
// the update frequency in the past 7 days around the current time of day.
// When there are entries within +/- 1 hour of the current time of day over the
// past week, the base probability is count / feedAge (where feedAge is clamped
// to [1, 7] days), boosted exponentially with hours since last check.
// Otherwise, it grows linearly with hours since last check so the expected
// number of refreshes over 4 hours (16 ticks at 15m) is ~1.0.
func feedRefreshProbability(j *frequencyJob) float64 {
	const gradient float64 = 5 / 102.0
	const maxExponentHours float64 = 12.0

	hoursSinceLastCheck := max(0.0, j.hoursSinceLastCheck)
	weight := 1 / 3.0

	if j.weeklyFeedOneHourBeforeAndAfterCount > 0 {
		weight = float64(j.weeklyFeedOneHourBeforeAndAfterCount) * (1 + math.Pow(8, min(hoursSinceLastCheck, maxExponentHours))/256)
	} else {
		weight += gradient * hoursSinceLastCheck
	}

	feedAge := min(7.0, max(1.0, j.ageDays))

	return min(1.0, weight/feedAge)
}

func isHit(probability float64) bool {
	return rand.Float64() < probability
}
