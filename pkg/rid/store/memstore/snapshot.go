package memstore

import (
	"github.com/interuss/dss/pkg/memstore"
	"github.com/interuss/dss/pkg/memstore/utils"
	dssmodels "github.com/interuss/dss/pkg/models"
	"github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/pb/ridpb/snapshotpb"
	"github.com/interuss/stacktrace"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (r *repo) GetSnapshot() func() (*raftpb.Snapshot, error) {
	s := r.state
	s.ISAs = s.ISAs.Clone()
	s.Subscriptions = s.Subscriptions.Clone()
	return s.snapshot
}

func (s state) snapshot() (*raftpb.Snapshot, error) {
	snap := &snapshotpb.Snapshot{
		Isas:          make(map[string]*snapshotpb.ISA, s.ISAs.Len()),
		Subscriptions: make(map[string]*snapshotpb.Subscription, s.Subscriptions.Len()),
	}
	for id, rec := range s.ISAs.All() {
		snap.Isas[id.String()] = &snapshotpb.ISA{
			Url:        rec.URL,
			Owner:      rec.Owner.String(),
			Cells:      dssmodels.CellUnionToProto(rec.Cells),
			StartTime:  timestamppb.New(rec.StartTime),
			EndTime:    timestamppb.New(rec.EndTime),
			AltitudeHi: utils.ClonePtr(rec.AltitudeHi),
			AltitudeLo: utils.ClonePtr(rec.AltitudeLo),
			Writer:     rec.Writer,
			UpdatedAt:  timestamppb.New(rec.UpdatedAt),
		}
	}
	for id, rec := range s.Subscriptions.All() {
		snap.Subscriptions[id.String()] = &snapshotpb.Subscription{
			Url:               rec.URL,
			NotificationIndex: int32(rec.NotificationIndex),
			Owner:             rec.Owner.String(),
			Cells:             dssmodels.CellUnionToProto(rec.Cells),
			StartTime:         timestamppb.New(rec.StartTime),
			EndTime:           timestamppb.New(rec.EndTime),
			AltitudeHi:        utils.ClonePtr(rec.AltitudeHi),
			AltitudeLo:        utils.ClonePtr(rec.AltitudeLo),
			Writer:            rec.Writer,
			UpdatedAt:         timestamppb.New(rec.UpdatedAt),
		}
	}

	if s.EvictionConfig != nil {
		snap.EvictionConfig = s.EvictionConfig.ToProto()
	}
	if !s.LastEviction.IsZero() {
		snap.LastEviction = timestamppb.New(s.LastEviction)
	}
	snap.EvictionDisabled = s.EvictionDisabled

	return &raftpb.Snapshot{AppSnapshot: &raftpb.Snapshot_RidSnapshot{RidSnapshot: snap}}, nil
}

func (r *repo) RestoreFromSnapshot(s *raftpb.Snapshot) error {
	snap := s.GetRidSnapshot()
	if snap == nil {
		return stacktrace.NewError("Expected an RID snapshot, got %T", s.GetAppSnapshot())
	}

	isas := make(map[dssmodels.ID]*isaRecord, len(snap.GetIsas()))
	subs := make(map[dssmodels.ID]*subscriptionRecord, len(snap.GetSubscriptions()))
	for key, pb := range snap.GetIsas() {
		id := dssmodels.ID(key)
		isas[id] = &isaRecord{
			ID:         id,
			URL:        pb.GetUrl(),
			Owner:      dssmodels.Owner(pb.GetOwner()),
			Cells:      dssmodels.CellUnionFromProto(pb.GetCells()),
			StartTime:  pb.GetStartTime().AsTime(),
			EndTime:    pb.GetEndTime().AsTime(),
			AltitudeHi: utils.ClonePtr(pb.AltitudeHi),
			AltitudeLo: utils.ClonePtr(pb.AltitudeLo),
			Writer:     pb.GetWriter(),
			UpdatedAt:  pb.GetUpdatedAt().AsTime(),
		}
	}
	for key, pb := range snap.GetSubscriptions() {
		id := dssmodels.ID(key)
		subs[id] = &subscriptionRecord{
			ID:                id,
			URL:               pb.GetUrl(),
			NotificationIndex: int(pb.GetNotificationIndex()),
			Owner:             dssmodels.Owner(pb.GetOwner()),
			Cells:             dssmodels.CellUnionFromProto(pb.GetCells()),
			StartTime:         pb.GetStartTime().AsTime(),
			EndTime:           pb.GetEndTime().AsTime(),
			AltitudeHi:        utils.ClonePtr(pb.AltitudeHi),
			AltitudeLo:        utils.ClonePtr(pb.AltitudeLo),
			Writer:            pb.GetWriter(),
			UpdatedAt:         pb.GetUpdatedAt().AsTime(),
		}
	}

	restored := state{
		ISAs:          memstore.NewTable(isas),
		Subscriptions: memstore.NewTable(subs),
	}
	if snap.GetEvictionConfig() != nil {
		restored.EvictionConfig = new(dssmodels.EvictionConfig)
		if err := restored.EvictionConfig.FromProto(snap.GetEvictionConfig()); err != nil {
			return stacktrace.Propagate(err, "invalid eviction config in snapshot")
		}
	}
	if snap.GetLastEviction() != nil {
		restored.LastEviction = snap.GetLastEviction().AsTime()
	}
	restored.EvictionDisabled = snap.GetEvictionDisabled()

	r.state = restored
	r.Checkpoint()
	return nil
}
