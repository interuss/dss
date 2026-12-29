package raftsystem

import (
	"testing"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/steps"
)

func TestRaftSystem(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: steps.Initialize,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"features"},
			Strict:   true,
			TestingT: t,
		},
	}
	if status := suite.Run(); status != 0 {
		t.Fatalf("godog exited with status %d", status)
	}
}
