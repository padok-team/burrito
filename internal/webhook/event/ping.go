package event

import (
	log "github.com/sirupsen/logrus"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PingEvent is sent by a provider when a webhook is created. It only checks that
// the endpoint is reachable, so there is nothing to do with it.
type PingEvent struct{}

func (e *PingEvent) Handle(_ client.Client) error {
	log.Infof("webhook ping received")
	return nil
}
