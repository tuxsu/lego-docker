package lego

import "lego-manager/internal/config"

func appendEAB(arguments []string, credentials config.EAB) []string {
	if !credentials.Enabled {
		return arguments
	}
	return append(arguments, "--eab", "--eab.kid", credentials.KID, "--eab.hmac", credentials.HMAC)
}
