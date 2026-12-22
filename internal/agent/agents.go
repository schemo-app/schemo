package agent

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Agent is one AI agent as the window lists it: one found on this computer, or one that called without
// being known to the app. Failure says why the app could not write to its config.
type Agent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Connected bool   `json:"connected"`
	Failure   string `json:"failure,omitempty"`
	LastAt    int64  `json:"lastAt,omitzero"`
	Today     int    `json:"today"`
}

// calls is who has called and how often. It is in memory on purpose: it says what is going on now.
type calls struct {
	mu  sync.Mutex
	by  map[string]*Agent
	day string
}

func newCalls() *calls { return &calls{by: map[string]*Agent{}} }

// count records a call.
func (c *calls) count(id, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if day := now.Format(time.DateOnly); day != c.day {
		c.day = day
		for _, agent := range c.by {
			agent.Today = 0
		}
	}
	agent := c.by[id]
	if agent == nil {
		agent = &Agent{ID: id, Name: name, Connected: true}
		c.by[id] = agent
	}
	agent.LastAt = now.UnixMilli()
	agent.Today++
}

func (c *calls) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.by)
}

// merged adds the calls to the agents found on this computer, then whoever else called, the latest
// first.
func (c *calls) merged(found []Agent) []Agent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := slices.Clone(found)
	var others []Agent
	for id, called := range c.by {
		at := slices.IndexFunc(out, func(agent Agent) bool { return agent.ID == id })
		if at < 0 {
			others = append(others, *called)
			continue
		}
		out[at].LastAt, out[at].Today = called.LastAt, called.Today
	}
	slices.SortFunc(others, func(a, b Agent) int { return cmp.Compare(b.LastAt, a.LastAt) })
	return append(out, others...)
}

// clientName is what an agent calls itself. The app's own relay sends the id the agent was connected
// under; anything else that speaks to the socket may send a title as well.
func clientName(session *mcp.ServerSession) (id, name string) {
	if params := session.InitializeParams(); params != nil && params.ClientInfo != nil {
		id, name = params.ClientInfo.Name, params.ClientInfo.Title
	}
	id = cmp.Or(id, "MCP client")
	return id, cmp.Or(name, id)
}
