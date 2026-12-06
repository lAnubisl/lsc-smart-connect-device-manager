package panel

import (
	"log"

	"lsc-smart-connect-device-manager/internal/deviceapi"
)

func apiError(operation string, err error) string {
	if err != nil {
		log.Printf("plug-web: %s: %v", operation, err)
	}
	return deviceapi.UserMessage(err)
}
