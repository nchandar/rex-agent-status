package rex

import (
	"context"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

// Block re-reads one block after an event. Labels come from the caller's last
// snapshot so a state change costs one rex call instead of a full Snapshot.
func (c *Client) Block(ctx context.Context, sessionID, session, tab, blockID string) (model.Agent, bool) {
	if sessionID == "" || blockID == "" {
		return model.Agent{}, false
	}
	start := time.Now()
	a, ok := c.blockAgent(ctx, sessionID, session, tab, "", blockID, c.cfg.Now())
	obs.TargetRead(time.Since(start), ok)
	return a, ok
}
