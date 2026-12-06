package panel

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"lsc-smart-connect-device-manager/internal/device"
)

func TestScheduleIdentityIncludesDeviceKind(t *testing.T) {
	var page strings.Builder
	for _, kind := range []device.Kind{device.Plug, device.Light} {
		form := scheduleForm{Ref: device.Ref{Kind: kind, ID: "desk"}, Complete: true, UpdateIcon: true}
		response := httptest.NewRecorder()
		render(response, "schedule", form)
		body := response.Body.String()
		for _, attribute := range []string{
			`id="schedule-icon-%s-desk"`, `id="schedule-editor-%s-desk"`,
			`id="schedule-save-%s-desk"`, `form="schedule-editor-%s-desk"`,
			`#schedule-save-%s-desk`,
		} {
			if want := fmt.Sprintf(attribute, kind); !strings.Contains(body, want) {
				t.Errorf("missing %s", want)
			}
		}
		page.WriteString(body)
		response = httptest.NewRecorder()
		render(response, "schedule-activation-response", form)
		if !strings.Contains(response.Body.String(), fmt.Sprintf(`id="schedule-icon-%s-desk"`, kind)) {
			t.Error("activation response targets a different icon")
		}
	}
	for _, kind := range []string{"plugs", "lights"} {
		for _, prefix := range []string{"schedule-icon-", "schedule-editor-", "schedule-save-"} {
			if strings.Count(page.String(), `id="`+prefix+kind+`-desk"`) != 1 {
				t.Error("schedule IDs must be unique across device collections")
			}
		}
	}
}
