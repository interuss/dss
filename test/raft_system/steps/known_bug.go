package steps

import (
	"context"
	"errors"

	"github.com/cucumber/godog"
)

// registerKnownBug makes a scenario tagged @known_bug skipped if it fails, and failed if it passes.
func registerKnownBug(sc *godog.ScenarioContext) {
	// knownBugSeen is whether the scenario is tagged @known_bug and failed.
	knownBugSeen := false
	sc.After(func(ctx context.Context, scenario *godog.Scenario, err error) (context.Context, error) {
		if knownBugSeen {
			return ctx, nil
		}
		for _, tag := range scenario.Tags {
			if tag.Name != "@known_bug" {
				continue
			}
			if err == nil {
				return ctx, errors.New("known bug fixed, remove the @known_bug tag")
			}
			knownBugSeen = true
			godog.Logf(ctx, "known bug: %v", err)
			return ctx, godog.ErrSkip
		}
		return ctx, nil
	})
}
