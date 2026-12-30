package consensus

import (
	"cmp"
	"time"

	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"google.golang.org/protobuf/types/known/durationpb"
)

// defaultDedupWindow covers 5 min of clock drift between nodes plus 1 min of commit delay.
// Larger values tolerate more drift but require more memory, smaller values may refuse legitimate proposals sooner.
// Monitoring test suite allows for 5 seconds of drift, 5 minutes has been chosen to increase margin while keeping memory requirement low
const defaultDedupWindow = 6 * time.Minute

// Parameters are the settings of a Raft group, shared by all its nodes.
type Parameters struct {
	// DedupWindow is the deduplication window: a proposal is refused once its timestamp is older than this window
	// before the newest applied proposal.
	DedupWindow time.Duration
}

func (p Parameters) toProto() *proposalpb.Parameters {
	return &proposalpb.Parameters{DedupWindow: durationpb.New(p.DedupWindow)}
}

// parametersFromProto returns the parameters of p, the default ones where absent.
func parametersFromProto(p *proposalpb.Parameters) Parameters {
	return Parameters{
		DedupWindow: cmp.Or(p.GetDedupWindow().AsDuration(), defaultDedupWindow),
	}
}
