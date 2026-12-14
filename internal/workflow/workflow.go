package workflow

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"gopkg.in/yaml.v3"
)

var (
	ErrCostCap       = errors.New("workflow: exceeded single-run cost cap")
	ErrMaxIterations = errors.New("workflow: exceeded loop maxIterations")
	ErrCycleDetected = errors.New("workflow: non-loop cycle detected in DAG")
)

// Defaults holds workflow-wide defaults (§4.19).
type Defaults struct {
	Model       string  `yaml:"model" json:"model"`
	Concurrency int     `yaml:"concurrency" json:"concurrency"`
	CostCapUSD  float64 `yaml:"costCapUSD" json:"costCapUSD"`
}

// Node represents a node on the Workflow canvas.
type Node struct {
	ID       string   `yaml:"id" json:"id"`
	Type     string   `yaml:"type" json:"type"` // trigger|agent|tool|cond|human|output
	Label    string   `yaml:"label" json:"label"`
	Icon     string   `yaml:"icon,omitempty" json:"icon,omitempty"`
	X        float32  `yaml:"x" json:"x"`
	Y        float32  `yaml:"y" json:"y"`
	Provider     string   `yaml:"provider,omitempty" json:"provider,omitempty"`
	Model        string   `yaml:"model,omitempty" json:"model,omitempty"`
	Effort       string   `yaml:"effort,omitempty" json:"effort,omitempty"`
	SubagentType string   `yaml:"subagentType,omitempty" json:"subagentType,omitempty"` // "" | "explore" | "plan" | "general" | "review" | custom
	Prompt       string   `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	Tools    []string `yaml:"tools,omitempty" json:"tools,omitempty"`
	Perm     string   `yaml:"permission,omitempty" json:"permission,omitempty"`
	Env      string   `yaml:"env,omitempty" json:"env,omitempty"`
	Expr     string   `yaml:"expr,omitempty" json:"expr,omitempty"`
	Detail   string   `yaml:"detail,omitempty" json:"detail,omitempty"`
	Status   string   `yaml:"-" json:"status,omitempty"` // ""|"running"|"done"|"wait"|"failed"
}

// Edge connects two nodes; loop edges return to an upstream node for bounded retries.
type Edge struct {
	From          string `yaml:"from" json:"from"`
	To            string `yaml:"to" json:"to"`
	Label         string `yaml:"label,omitempty" json:"label,omitempty"`
	Branch        string `yaml:"branch,omitempty" json:"branch,omitempty"` // "yes" | "no" | ""
	Loop          bool   `yaml:"loop,omitempty" json:"loop,omitempty"`
	MaxIterations int    `yaml:"maxIterations,omitempty" json:"maxIterations,omitempty"`
}

// Workflow is serializable to .omni/workflows/*.yaml (§4.19).
type Workflow struct {
	ID        string   `yaml:"id" json:"id"`
	ProjectID string   `yaml:"projectId,omitempty" json:"projectId,omitempty"` // "" = global; non-empty = bound to a specific project
	Name      string   `yaml:"name" json:"name"`
	Desc      string   `yaml:"desc,omitempty" json:"desc,omitempty"`
	Category  string   `yaml:"category,omitempty" json:"category,omitempty"` // "aigc" | "dev" | "research"
	Template  string   `yaml:"template,omitempty" json:"template,omitempty"`
	Version   int      `yaml:"version" json:"version"`
	Published bool     `yaml:"published" json:"published"`
	LastRun   string   `yaml:"lastRun,omitempty" json:"lastRun,omitempty"`
	Defaults  Defaults `yaml:"defaults" json:"defaults"`
	Nodes     []Node   `yaml:"nodes" json:"nodes"`
	Edges     []Edge   `yaml:"edges" json:"edges"`
}

// MarshalYAML serializes the workflow to .omni/workflows/<name>.yaml format.
func (w *Workflow) MarshalYAML() ([]byte, error) {
	return yaml.Marshal(w)
}

// ParseYAML parses a workflow YAML document.
func ParseYAML(data []byte) (*Workflow, error) {
	var w Workflow
	if err := yaml.Unmarshal(data, &w); err != nil {
		return nil, err
	}
	return &w, nil
}

// NodeResult is returned by NodeRunner for each executed node.
type NodeResult struct {
	Output  string
	Branch  string  // for cond nodes: "yes" or "no"
	CostUSD float64
}

// NodeRunner executes a single node during workflow run.
type NodeRunner func(ctx context.Context, n Node, iter int) (NodeResult, error)

// Event reports real-time node execution progress to the canvas and log drawer.
type Event struct {
	NodeID  string
	Status  string
	Message string
}

// Execute runs wf in topological order, respecting concurrency, costCapUSD,
// conditional branching, and bounded loop retries (§4.19).
func Execute(ctx context.Context, wf *Workflow, runner NodeRunner, onEvent func(Event)) error {
	nodeMap := make(map[string]Node, len(wf.Nodes))
	for _, n := range wf.Nodes {
		nodeMap[n.ID] = n
	}

	// Build DAG excluding loop edges and detect accidental non-loop cycles.
	outEdges := make(map[string][]Edge)
	loopEdges := make(map[string][]Edge)
	inDeg := make(map[string]int, len(wf.Nodes))
	for _, n := range wf.Nodes {
		inDeg[n.ID] = 0
	}
	for _, e := range wf.Edges {
		if e.Loop {
			loopEdges[e.From] = append(loopEdges[e.From], e)
			continue
		}
		outEdges[e.From] = append(outEdges[e.From], e)
		inDeg[e.To]++
	}

	// Cycle check via Kahn's algorithm on DAG edges.
	{
		deg := make(map[string]int, len(inDeg))
		var q []string
		for id, d := range inDeg {
			deg[id] = d
			if d == 0 {
				q = append(q, id)
			}
		}
		visited := 0
		for len(q) > 0 {
			cur := q[0]
			q = q[1:]
			visited++
			for _, e := range outEdges[cur] {
				deg[e.To]--
				if deg[e.To] == 0 {
					q = append(q, e.To)
				}
			}
		}
		if visited != len(wf.Nodes) {
			return ErrCycleDetected
		}
	}

	conc := wf.Defaults.Concurrency
	if conc <= 0 {
		conc = 2
	}
	sem := make(chan struct{}, conc)

	var (
		mu         sync.Mutex
		totalCost  float64
		loopCounts = make(map[string]int)
		nodeIters  = make(map[string]int)
		firstErr   error
	)

	emit := func(ev Event) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	// Execute wave-by-wave starting from roots; a loop edge re-queues its target.
	ready := []string{}
	for _, n := range wf.Nodes {
		if inDeg[n.ID] == 0 {
			ready = append(ready, n.ID)
		}
	}

	remIn := make(map[string]int, len(inDeg))
	for k, v := range inDeg {
		remIn[k] = v
	}

	for len(ready) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := ready
		ready = nil

		var wg sync.WaitGroup
		var nextMu sync.Mutex
		var nextBatch []string

		for _, id := range batch {
			mu.Lock()
			if firstErr != nil {
				mu.Unlock()
				break
			}
			if wf.Defaults.CostCapUSD > 0 && totalCost >= wf.Defaults.CostCapUSD {
				firstErr = ErrCostCap
				mu.Unlock()
				break
			}
			nodeIters[id]++
			iter := nodeIters[id]
			mu.Unlock()

			n := nodeMap[id]
			wg.Add(1)
			sem <- struct{}{}
			go func(node Node, attempt int) {
				defer func() {
					<-sem
					wg.Done()
				}()
				emit(Event{NodeID: node.ID, Status: "running", Message: fmt.Sprintf("开始执行 %s (第 %d 次)", node.Label, attempt)})
				res, err := runner(ctx, node, attempt)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					emit(Event{NodeID: node.ID, Status: "failed", Message: err.Error()})
					return
				}
				mu.Lock()
				totalCost += res.CostUSD
				if wf.Defaults.CostCapUSD > 0 && totalCost > wf.Defaults.CostCapUSD && firstErr == nil {
					firstErr = ErrCostCap
				}
				mu.Unlock()
				emit(Event{NodeID: node.ID, Status: "done", Message: res.Output})

				// Check if a loop edge matches the condition result
				for _, le := range loopEdges[node.ID] {
					if node.Type == "cond" && le.Branch != "" && le.Branch != res.Branch {
						continue
					}
					edgeKey := le.From + "->" + le.To
					mu.Lock()
					loopCounts[edgeKey]++
					cnt := loopCounts[edgeKey]
					maxIter := le.MaxIterations
					if maxIter <= 0 {
						maxIter = 2
					}
					if cnt > maxIter {
						if firstErr == nil {
							firstErr = ErrMaxIterations
						}
						mu.Unlock()
						emit(Event{NodeID: node.ID, Status: "failed", Message: fmt.Sprintf("重试循环超过上限 (%d)", maxIter)})
						return
					}
					mu.Unlock()
					nextMu.Lock()
					nextBatch = append(nextBatch, le.To)
					nextMu.Unlock()
					return
				}

				// Advance DAG successors
				for _, e := range outEdges[node.ID] {
					if node.Type == "cond" && e.Branch != "" && e.Branch != res.Branch {
						continue
					}
					nextMu.Lock()
					remIn[e.To]--
					if remIn[e.To] <= 0 {
						remIn[e.To] = inDeg[e.To]
						nextBatch = append(nextBatch, e.To)
					}
					nextMu.Unlock()
				}
			}(n, iter)
		}
		wg.Wait()
		if firstErr != nil {
			return firstErr
		}
		ready = nextBatch
	}
	return firstErr
}
