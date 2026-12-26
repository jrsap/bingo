package bingo

import "sync"

type Broker struct {
	mu          sync.Mutex
	subscribers map[string]map[chan struct{}]struct{}
}

func NewBroker() *Broker {
	return &Broker{subscribers: make(map[string]map[chan struct{}]struct{})}
}

func (b *Broker) Subscribe(cardID string) (<-chan struct{}, func()) {
	channel := make(chan struct{}, 1)
	b.mu.Lock()
	if b.subscribers[cardID] == nil {
		b.subscribers[cardID] = make(map[chan struct{}]struct{})
	}
	b.subscribers[cardID][channel] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subscribers[cardID], channel)
			if len(b.subscribers[cardID]) == 0 {
				delete(b.subscribers, cardID)
			}
			close(channel)
			b.mu.Unlock()
		})
	}
	return channel, cancel
}

func (b *Broker) Publish(cardID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for channel := range b.subscribers[cardID] {
		select {
		case channel <- struct{}{}:
		default:
		}
	}
}
