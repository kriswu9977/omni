package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Checkpoint persists per-node completed outputs for a workflow run so interrupted
// or partially failed long-running pipelines (short drama rendering, multi-SKU batch)
// can resume from the exact failed node without re-spending upstream API costs.
type Checkpoint struct {
	mu             sync.Mutex                `json:"-"`
	RunID          string                    `json:"runId"`
	WorkflowID     string                    `json:"workflowId"`
	UpdatedAt      time.Time                 `json:"updatedAt"`
	InitialInputs  map[string]any            `json:"initialInputs,omitempty"`
	CompletedNodes map[string]map[string]any `json:"completedNodes,omitempty"`
	NodeStatuses   map[string]string         `json:"nodeStatuses,omitempty"`
	FailedNodeID   string                    `json:"failedNodeId,omitempty"`
	TotalCostUSD   float64                   `json:"totalCostUsd,omitempty"`
}

// NewCheckpoint creates an initialized Checkpoint.
func NewCheckpoint(runID, wfID string, initialInputs map[string]any) *Checkpoint {
	inCopy := make(map[string]any, len(initialInputs))
	for k, v := range initialInputs {
		inCopy[k] = v
	}
	return &Checkpoint{
		RunID:          runID,
		WorkflowID:     wfID,
		UpdatedAt:      time.Now().UTC(),
		InitialInputs:  inCopy,
		CompletedNodes: map[string]map[string]any{},
		NodeStatuses:   map[string]string{},
	}
}

// RecordNode atomically records a node's execution status & structured outputs into cp.
func (cp *Checkpoint) RecordNode(nodeID, status string, outputs map[string]any, totalCost float64) {
	if cp == nil || nodeID == "" {
		return
	}
	cp.mu.Lock()
	defer cp.mu.Unlock()
	if cp.CompletedNodes == nil {
		cp.CompletedNodes = map[string]map[string]any{}
	}
	if cp.NodeStatuses == nil {
		cp.NodeStatuses = map[string]string{}
	}
	cp.UpdatedAt = time.Now().UTC()
	cp.NodeStatuses[nodeID] = status
	cp.TotalCostUSD = totalCost
	if status == "done" || status == "warn" || status == "cached" || status == "pinned" {
		outCopy := make(map[string]any, len(outputs))
		for k, v := range outputs {
			outCopy[k] = v
		}
		cp.CompletedNodes[nodeID] = outCopy
		if cp.FailedNodeID == nodeID {
			cp.FailedNodeID = ""
		}
	} else if status == "failed" {
		cp.FailedNodeID = nodeID
	}
}

// CloneCompleted returns a shallow copy of cached outputs for nodeID if it completed cleanly.
func (cp *Checkpoint) CloneCompleted(nodeID string) (map[string]any, bool) {
	if cp == nil || nodeID == "" {
		return nil, false
	}
	cp.mu.Lock()
	defer cp.mu.Unlock()
	if cp.FailedNodeID == nodeID {
		return nil, false
	}
	st := cp.NodeStatuses[nodeID]
	if st != "done" && st != "warn" && st != "cached" && st != "pinned" {
		return nil, false
	}
	src, ok := cp.CompletedNodes[nodeID]
	if !ok {
		return nil, false
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out, true
}

// SaveCheckpoint writes cp atomically to path.
func SaveCheckpoint(path string, cp *Checkpoint) error {
	if path == "" || cp == nil {
		return nil
	}
	cp.mu.Lock()
	raw, err := json.MarshalIndent(cp, "", "  ")
	cp.mu.Unlock()
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ckpt-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, path)
}

// LoadCheckpoint reads a persisted Checkpoint JSON file from disk.
func LoadCheckpoint(path string) (*Checkpoint, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cp Checkpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return nil, err
	}
	if cp.CompletedNodes == nil {
		cp.CompletedNodes = map[string]map[string]any{}
	}
	if cp.NodeStatuses == nil {
		cp.NodeStatuses = map[string]string{}
	}
	return &cp, nil
}
