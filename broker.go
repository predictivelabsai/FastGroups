package main

import "sync"

// Broker fans new messages out to every open SSE stream. Each stream renders
// the message for its own viewer (own vs. others' bubble).
type Broker struct {
	mu     sync.Mutex
	subs   map[chan Message]int64 // channel -> viewer user id
	closed bool
}

func NewBroker() *Broker { return &Broker{subs: map[chan Message]int64{}} }

func (b *Broker) Subscribe(userID int64) chan Message {
	ch := make(chan Message, 32)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		close(ch)
		return ch
	}
	b.subs[ch] = userID
	return ch
}

func (b *Broker) Unsubscribe(ch chan Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.subs[ch]; ok {
		delete(b.subs, ch)
		close(ch)
	}
}

func (b *Broker) Publish(m Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- m:
		default: // slow client: drop; it catches up on the next page load
		}
	}
}

func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for ch := range b.subs {
		close(ch)
		delete(b.subs, ch)
	}
}
