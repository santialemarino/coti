package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoad_QueueStaleAfter(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        time.Duration
	}{
		{"default", "", 7 * 24 * time.Hour},
		{"configured", "11", 11 * 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := minimalEnv()
			env["QUEUE_STALE_AFTER_DAYS"] = tc.value
			setEnv(t, env)
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.RFQ.QueueStaleAfter != tc.want {
				t.Errorf("QueueStaleAfter = %v, want %v", cfg.RFQ.QueueStaleAfter, tc.want)
			}
		})
	}
}

func TestLoad_QueueStaleAfterReportsEveryProblem(t *testing.T) {
	for _, value := range []string{"0", "-1"} {
		t.Run(value, func(t *testing.T) {
			env := minimalEnv()
			env["QUEUE_STALE_AFTER_DAYS"] = value
			env["QUOTE_FOLLOWUP_BATCH_SIZE"] = "0"
			setEnv(t, env)
			_, err := Load()
			if err == nil {
				t.Fatal("Load() succeeded with invalid thresholds")
			}
			for _, problem := range []string{"QUEUE_STALE_AFTER_DAYS must be greater than zero", "QUOTE_FOLLOWUP_BATCH_SIZE must be greater than zero"} {
				if !strings.Contains(err.Error(), problem) {
					t.Errorf("Load() = %v, missing %q", err, problem)
				}
			}
		})
	}
}
