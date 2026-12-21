// SPDX-FileCopyrightText: 2026 Latere AI
// SPDX-License-Identifier: MIT

package main

import (
	"net/http"

	"latere.ai/x/origo/internal/events"
)

// newEvents builds the push event dispatcher of spec 008 from the
// configuration and registers its loops. With ORIGO_EVENTS_URL unset the
// dispatcher is off: Enqueue and Emit do nothing and Run only waits.
// The live set of spec 005 tells the repair sweep which nodes' journals
// are nobody's: those of a node not heard for ORIGO_REPAIR_UNHEARD.
func (n *node) newEvents() error {
	d, err := events.New(events.Options{
		Log: n.log, Node: n.cfg.NodeName, URL: n.cfg.EventsURL, Secret: n.cfg.EventsSecret,
		Client:         &http.Client{Transport: outboundTransport(), Timeout: events.DeliveryTimeout},
		Members:        n.set,
		RepairInterval: n.cfg.RepairInterval, RepairUnheard: n.cfg.RepairUnheard,
		Metrics: n.metrics, Logger: n.logger, Failpoint: n.failpoint,
	})
	if err != nil {
		return err
	}
	n.events = d
	n.background = append(n.background, d.Run)
	return nil
}
