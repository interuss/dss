package raftsystem

import (
	"flag"
	"path/filepath"
	"testing"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/steps"
)

var feature = flag.String("feature", "", "File of features/ to run, all of them if empty")

func TestRaftSystem(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: steps.Initialize,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{filepath.Join("features", *feature)},
			Strict:   true,
			TestingT: t,
		},
	}
	if status := suite.Run(); status != 0 {
		t.Fatalf("godog exited with status %d", status)
	}
}
