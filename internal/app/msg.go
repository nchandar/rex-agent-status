package app

import (
	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

type rexEventMsg struct{ Event rex.Event }

type streamClosedMsg struct{}

type snapshotMsg struct {
	Agents []model.Agent
	Err    error
}

type enrichMsg struct {
	Key  cacheKey
	Info harness.Info
	OK   bool
}

type enrichTickMsg struct{}

type retryMsg struct{}

// streamRestartMsg reopens the event stream after a recovered watch panic.
type streamRestartMsg struct{}

type refreshTickMsg struct{}

// blockRef names one Rex block inside its session.
type blockRef struct {
	session string
	block   string
}

type blockResult struct {
	Ref   blockRef
	Agent model.Agent
	OK    bool
}

type blockMsg struct{ Results []blockResult }

type jumpDoneMsg struct{ Err error }
