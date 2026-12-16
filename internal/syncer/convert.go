package syncer

import (
	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/mallowen-protocol"
)

// FromDomain maps a local operation to the wire format.
func FromDomain(op domain.Op) protocol.Op {
	return protocol.Op{
		ID: op.ID, DeviceID: op.DeviceID, Entity: op.Entity, EntityID: op.EntityID,
		Field: op.Field, Value: op.Value, HLC: op.HLC, CreatedAt: op.CreatedAt,
		ServerSeq: op.ServerSeq,
	}
}

// DomainOp maps a wire operation back to the local shape. Pulled operations
// are remote, so they are never pushed again.
func DomainOp(op protocol.Op) domain.Op {
	return domain.Op{
		ID: op.ID, DeviceID: op.DeviceID, Entity: op.Entity, EntityID: op.EntityID,
		Field: op.Field, Value: op.Value, HLC: op.HLC, CreatedAt: op.CreatedAt,
		ServerSeq: op.ServerSeq, Remote: true,
	}
}

// DomainOps maps pulled wire operations to local operations, marked remote.
func DomainOps(result protocol.PullResult) []domain.Op {
	out := make([]domain.Op, 0, len(result.Ops))
	for _, op := range result.Ops {
		out = append(out, DomainOp(op))
	}
	return out
}

// Snapshot is a point-in-time SQLite database and the sequence it covers.
type Snapshot struct {
	Seq  int64
	Data []byte
}
