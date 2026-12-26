package bingo

import (
	"testing"
	"time"
)

func TestBrokerPublishesAndCancelsSubscriptions(t *testing.T) {
	broker := NewBroker()
	first, cancelFirst := broker.Subscribe("card")
	second, cancelSecond := broker.Subscribe("card")
	defer cancelSecond()

	broker.Publish("card")
	for name, channel := range map[string]<-chan struct{}{"first": first, "second": second} {
		select {
		case <-channel:
		case <-time.After(time.Second):
			t.Fatalf("%s subscriber did not receive an update", name)
		}
	}

	cancelFirst()
	cancelFirst()
	broker.Publish("card")
	select {
	case <-second:
	case <-time.After(time.Second):
		t.Fatal("remaining subscriber did not receive an update")
	}
	if _, open := <-first; open {
		t.Fatal("canceled subscription is still open")
	}
	broker.Publish("missing")
}
