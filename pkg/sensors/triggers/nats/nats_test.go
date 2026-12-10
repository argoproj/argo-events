/*
Copyright 2018 The Argoproj Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package nats

import (
	"crypto/tls"
	"fmt"
	"testing"
	"time"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	"github.com/argoproj/argo-events/pkg/shared/logging"
	sharedtls "github.com/argoproj/argo-events/pkg/shared/tls"
	sharedutil "github.com/argoproj/argo-events/pkg/shared/util"
	"github.com/nats-io/nats-server/v2/server"
	natslib "github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

func TestNewNATSTrigger_HandshakeFirstServer(t *testing.T) {
	key, cert, _, err := sharedtls.CreateCerts("test", []string{"localhost"}, time.Now().Add(time.Hour), true, false)
	require.NoError(t, err)
	keyPair, err := tls.X509KeyPair(cert, key)
	require.NoError(t, err)
	natsServer, err := server.NewServer(&server.Options{
		Host:              "127.0.0.1",
		Port:              -1,
		NoLog:             true,
		NoSigs:            true,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{keyPair}, MinVersion: tls.VersionTLS12},
		TLSHandshakeFirst: true,
	})
	require.NoError(t, err)
	go natsServer.Start()
	require.True(t, natsServer.ReadyForConnections(5*time.Second), "nats server did not start")
	t.Cleanup(func() {
		natsServer.Shutdown()
		natsServer.WaitForShutdown()
	})

	for _, tlsHandshakeFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("tlsHandshakeFirst=%t", tlsHandshakeFirst), func(t *testing.T) {
			t.Parallel() // the failing connect waits out the client's connect timeout
			trigger := &v1alpha1.Trigger{Template: &v1alpha1.TriggerTemplate{
				Name: "nats-trigger",
				NATS: &v1alpha1.NATSTrigger{
					URL:               natsServer.ClientURL(),
					Subject:           "events.test",
					TLS:               &v1alpha1.TLSConfig{InsecureSkipVerify: true},
					TLSHandshakeFirst: tlsHandshakeFirst,
				},
			}}
			connections := sharedutil.NewStringKeyedMap[*natslib.Conn]()

			natsTrigger, err := NewNATSTrigger(&v1alpha1.Sensor{}, trigger, connections, logging.NewArgoEventsLogger())

			if !tlsHandshakeFirst {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			defer natsTrigger.Conn.Close()
			require.True(t, natsTrigger.Conn.IsConnected())
		})
	}
}
