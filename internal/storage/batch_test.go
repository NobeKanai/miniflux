// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage // import "miniflux.app/v2/internal/storage"

import (
	"math"
	"testing"
)

func TestFeedRefreshProbability(t *testing.T) {
	const epsilon = 1e-9

	tests := []struct {
		name     string
		job      frequencyJob
		expected float64
	}{
		{
			name: "zero count fresh check mature feed",
			job: frequencyJob{
				weeklyFeedOneHourBeforeAndAfterCount: 0,
				ageDays:                              30,
				hoursSinceLastCheck:                  0,
			},
			expected: (1.0 / 3.0) / 7.0,
		},
		{
			name: "zero count brand new feed floors age at 1 day",
			job: frequencyJob{
				weeklyFeedOneHourBeforeAndAfterCount: 0,
				ageDays:                              0,
				hoursSinceLastCheck:                  0,
			},
			expected: 1.0 / 3.0,
		},
		{
			name: "zero count grows linearly with hours since last check",
			job: frequencyJob{
				weeklyFeedOneHourBeforeAndAfterCount: 0,
				ageDays:                              7,
				hoursSinceLastCheck:                  4,
			},
			expected: ((1.0 / 3.0) + (5.0/102.0)*4.0) / 7.0,
		},
		{
			name: "active window count scales and boosts exponentially",
			job: frequencyJob{
				weeklyFeedOneHourBeforeAndAfterCount: 2,
				ageDays:                              7,
				hoursSinceLastCheck:                  3,
			},
			// 2 * (1 + 8^3 / 256) / 7 = 2 * (1 + 2) / 7 = 6/7
			expected: 6.0 / 7.0,
		},
		{
			name: "long dormant feed caps cleanly at 1.0 without infinity overflow",
			job: frequencyJob{
				weeklyFeedOneHourBeforeAndAfterCount: 1,
				ageDays:                              7,
				hoursSinceLastCheck:                  500, // 8^500 would overflow float64 without clamping
			},
			expected: 1.0,
		},
		{
			name: "negative hours due to clock skew clamps to 0",
			job: frequencyJob{
				weeklyFeedOneHourBeforeAndAfterCount: 0,
				ageDays:                              7,
				hoursSinceLastCheck:                  -2,
			},
			expected: (1.0 / 3.0) / 7.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := feedRefreshProbability(&tt.job)
			if math.IsNaN(got) || math.IsInf(got, 0) {
				t.Fatalf("got non-finite probability %v", got)
			}
			if math.Abs(got-tt.expected) > epsilon {
				t.Fatalf("got %.12f, want %.12f", got, tt.expected)
			}
		})
	}
}
