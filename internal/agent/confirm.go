package agent

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"

	"schemo/internal/domain"
)

// confirmTimeout bounds how long a send waits for the person. A window nobody is sitting at must
// not hold an agent forever, and an agent's own timeout is shorter than most people's patience.
const confirmTimeout = 2 * time.Minute

// ConfirmRequest is what the window is asked: an agent wants to send this, here, now.
type ConfirmRequest struct {
	ID          string `json:"id"`
	Agent       string `json:"agent"`
	Method      string `json:"method"`
	URL         string `json:"url"`
	Workspace   string `json:"workspace"`
	Name        string `json:"name"`
	Environment string `json:"environment,omitempty"`
	Color       string `json:"color,omitempty"`
}

// confirmations holds sends awaiting an answer: the question goes out as an event and the answer comes
// back on a channel, so nothing polls.
type confirmations struct {
	notifier domain.Notifier
	mu       sync.Mutex
	pending  map[string]chan bool
}

func newConfirmations(notifier domain.Notifier) *confirmations {
	return &confirmations{notifier: notifier, pending: map[string]chan bool{}}
}

// ask publishes the question and waits for one of three answers: yes, no, or nobody said anything
// in time. Each ends the wait, and the entry never outlives the call it was made for.
func (c *confirmations) ask(ctx context.Context, ask ConfirmRequest) (bool, error) {
	ask.ID = rand.Text()

	answer := make(chan bool, 1)
	c.mu.Lock()
	c.pending[ask.ID] = answer
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, ask.ID)
		c.mu.Unlock()
	}()

	c.notifier.Publish(TopicConfirm, ask)

	select {
	case allow := <-answer:
		return allow, nil
	case <-time.After(confirmTimeout):
		return false, errors.New("nobody confirmed this send in the app within two minutes")
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// answer delivers the window's decision. An id nobody is waiting for is a confirmation that already
// timed out — answering it is late rather than wrong, and it changes nothing.
func (c *confirmations) answer(id string, allow bool) {
	c.mu.Lock()
	answer, ok := c.pending[id]
	c.mu.Unlock()
	if !ok {
		return
	}
	select {
	case answer <- allow:
	default:
	}
}
