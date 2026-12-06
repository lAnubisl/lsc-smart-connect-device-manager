package app

import (
	"log"

	"lsc-smart-connect-device-manager/internal/scheduling"
)

// scheduleReporter connects execution diagnostics to both logs and panel status.
type scheduleReporter struct{ status *scheduling.ExecutionStatus }

func (r scheduleReporter) Report(report scheduling.ExecutionReport) {
	r.status.Report(report)
	if report.Stage == scheduling.AttemptRecorded {
		return
	}
	log.Printf("plug-web: scheduled power %s/%s on=%t stage=%s: %v",
		report.Event.Target.Kind, report.Event.Target.ID, report.Event.On, report.Stage, report.Err)
}
