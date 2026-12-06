package panel

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
	"lsc-smart-connect-device-manager/internal/scheduling"
)

func TestScheduleExecutionStatusOmitsDiagnosticErrors(t *testing.T) {
	target := device.Ref{ID: "desk", Kind: device.Light}
	var status scheduling.ExecutionStatus
	app := &web{schedules: &scheduleServiceFake{}, calendar: calendarFake{}, executions: &status}
	for _, stage := range []scheduling.ExecutionStage{
		scheduling.PersistenceFailed, scheduling.AttemptRecorded, scheduling.CommandConfirmed, scheduling.CommandFailed,
	} {
		status.Report(scheduling.ExecutionReport{
			Event:       scheduling.Event{Target: target, On: true},
			ScheduledAt: time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC), ReportedAt: time.Now(),
			Stage: stage, Err: errors.New("private-api-token-and-path"),
		})
		response := httptest.NewRecorder()
		render(response, "schedule", app.scheduleForm(target))
		body := response.Body.String()
		if !strings.Contains(body, "Last scheduled turn-on at 2026-11-19 17:00 UTC:") || strings.Contains(body, "private-api-token-and-path") {
			t.Fatalf("unsafe or missing execution status: %s", body)
		}
		if stage == scheduling.AttemptRecorded && !strings.Contains(body, "confirmation pending") {
			t.Fatal("recorded attempt was presented as a confirmed command")
		}
	}
}
