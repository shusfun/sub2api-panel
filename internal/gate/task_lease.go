package gate

import (
	"context"
	"errors"
	"time"

	"sub2api-panel/internal/fleetproto"
)

type taskLeaseKey struct{}

// TaskLease identifies the active center lease for a running command.
type TaskLease struct {
	CommandID  string
	OpID       string
	Attempt    int
	LeaseToken string
}

// WithTaskLease attaches lease metadata to ctx for downstream executors.
func WithTaskLease(ctx context.Context, lease TaskLease) context.Context {
	return context.WithValue(ctx, taskLeaseKey{}, lease)
}

// TaskLeaseFromContext retrieves lease metadata attached to ctx.
func TaskLeaseFromContext(ctx context.Context) (TaskLease, bool) {
	lease, ok := ctx.Value(taskLeaseKey{}).(TaskLease)
	return lease, ok
}

// CheckExecutionLease revalidates the active lease with the center immediately
// before performing a side effect.
func (a *Agent) CheckExecutionLease(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	lease, ok := TaskLeaseFromContext(ctx)
	if !ok {
		return nil
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req := fleetproto.CommandLeaseRequest{Attempt: lease.Attempt, LeaseToken: lease.LeaseToken}
	if _, err := a.center.Call(checkCtx, "POST", "/gate/commands/"+lease.CommandID+"/renew", req, nil); err != nil {
		return errors.New("command lease lost")
	}
	return nil
}
