package sensor

import (
	"sync"
	"testing"
	"time"

	nats "github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	jetstreambase "github.com/argoproj/argo-events/pkg/eventbus/jetstream/base"
)

// When a subscription is shut down, processMsgs can exit while pullSubscribe still holds a message it has
// fetched but not handed over. pullSubscribe must still react to the close signal, otherwise
// shutdownSubscriptions blocks forever and the trigger never resubscribes.
func TestPullSubscribeClosesWhileHoldingMessage(t *testing.T) {
	natsServer := startJetStreamServer(t, t.TempDir(), -1)

	nc, err := nats.Connect(natsServer.ClientURL())
	require.NoError(t, err)
	t.Cleanup(nc.Close)
	js, err := nc.JetStream()
	require.NoError(t, err)
	_, err = js.AddStream(&nats.StreamConfig{Name: "default", Subjects: []string{"default.*.*"}})
	require.NoError(t, err)
	subscription, err := js.PullSubscribe("default.source.event", "durable", nats.AckExplicit(), nats.DeliverNew())
	require.NoError(t, err)
	_, err = js.Publish("default.source.event", []byte("{}"))
	require.NoError(t, err)

	conn := &JetstreamTriggerConn{
		JetstreamConnection: &jetstreambase.JetstreamConnection{Logger: zap.NewNop().Sugar()},
	}
	msgChannel := make(chan *nats.Msg) // never read from, as if processMsgs had already exited
	closeCh := make(chan struct{})
	wg := sync.WaitGroup{}
	wg.Add(1)
	go conn.pullSubscribe(subscription, msgChannel, closeCh, &wg)

	// wait for pullSubscribe to have fetched the message
	require.Eventually(t, func() bool {
		info, err := subscription.ConsumerInfo()
		return err == nil && info.NumAckPending == 1
	}, 10*time.Second, 10*time.Millisecond)
	// let it move on to handing the message over
	time.Sleep(100 * time.Millisecond)

	select {
	case closeCh <- struct{}{}:
	case <-time.After(5 * time.Second):
		t.Fatal("pullSubscribe did not react to the close signal while holding a message")
	}
	wg.Wait()
}
