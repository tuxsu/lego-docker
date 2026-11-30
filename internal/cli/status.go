package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"lego-manager/internal/logging"
	"lego-manager/internal/manager"
)

func statusCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "status", Short: "Inspect certificate, deployment and schedule state", Args: noArguments,
		RunE: func(command *cobra.Command, _ []string) error {
			format, _ := command.Flags().GetString("output")
			if format != "text" && format != "json" {
				return &reportedError{message: "status output must be text or json"}
			}
			configuration, err := LoadConfig(command)
			if err != nil {
				return err
			}
			logger, _, err := logging.New(configuration.Logging, command.ErrOrStderr(), command.ErrOrStderr(), configuration.Secrets())
			if err != nil {
				return err
			}
			name, _ := command.Flags().GetString("name")
			statuses, operationError := manager.New(configuration, logger).Status(command.Context(), name)
			var outputError error
			if format == "json" {
				outputError = json.NewEncoder(command.OutOrStdout()).Encode(statuses)
			} else {
				for _, status := range statuses {
					notBefore, notAfter := "unknown", "unknown"
					if status.NotBefore != nil {
						notBefore = status.NotBefore.Format(time.RFC3339)
					}
					if status.NotAfter != nil {
						notAfter = status.NotAfter.Format(time.RFC3339)
					}
					nextCheck := "unknown"
					if status.Schedule.NextCheck != nil {
						nextCheck = status.Schedule.NextCheck.Format(time.RFC3339)
					}
					_, err := fmt.Fprintf(command.OutOrStdout(),
						"%s: %s\n  domains: %s\n  server: %s\n  key_type: %s\n  not_before: %s\n  not_after: %s\n  fingerprint: %s\n  matches_configuration: %t\n  deployment: %s\n  schedule: %s (cron: %s, timezone: %s, next_check: %s)\n",
						status.Name, status.State, strings.Join(status.Domains, ", "), status.Server, status.KeyType,
						notBefore, notAfter, status.Fingerprint, status.MatchesConfiguration,
						status.Deployment.State, status.Schedule.State, status.Schedule.Cron, status.Schedule.Timezone, nextCheck)
					outputError = errors.Join(outputError, err)
				}
			}
			if operationError != nil {
				logger.Named("cli").Error("status failed", zap.Error(operationError))
			}
			return businessError("status", errors.Join(operationError, outputError, logger.Sync()))
		},
	}
	command.Flags().String("name", "", "Select one managed certificate")
	command.Flags().String("output", "text", "Output format: text or json")
	return command
}
