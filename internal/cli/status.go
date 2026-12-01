package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/manager"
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
					nextCheck, nextRetry := "unknown", "none"
					if status.Schedule.NextCheck != nil {
						nextCheck = status.Schedule.NextCheck.Format(time.RFC3339)
					}
					if status.Schedule.NextRetry != nil {
						nextRetry = status.Schedule.NextRetry.Format(time.RFC3339Nano)
					}
					_, err := fmt.Fprintf(command.OutOrStdout(),
						"%s: %s\n  domains: %s\n  server: %s\n  key_type: %s\n  not_before: %s\n  not_after: %s\n  fingerprint: %s\n  matches_configuration: %t\n  deployment: %s\n  schedule: %s (cron: %s, timezone: %s, next_check: %s, next_retry: %s)\n",
						status.Name, status.State, strings.Join(status.Domains, ", "), status.Server, status.KeyType,
						notBefore, notAfter, status.Fingerprint, status.MatchesConfiguration,
						status.Deployment.State, status.Schedule.State, status.Schedule.Cron, status.Schedule.Timezone, nextCheck, nextRetry)
					outputError = errors.Join(outputError, err)
					selected := status.SelectedCA
					recorded := "unknown"
					if status.RecordedCA != nil {
						recorded = fmt.Sprintf("%s (server: %s, email: %s)", status.RecordedCA.Name, status.RecordedCA.Server, status.RecordedCA.Email)
					}
					_, err = fmt.Fprintf(command.OutOrStdout(),
						"  selected_ca: %s (server: %s, email: %s)\n  recorded_ca: %s\n  ca_match: %s\n  paused_reason: %s\n",
						selected.Name, selected.Server, selected.Email, recorded, status.CAMatch, status.Deployment.PausedReason)
					outputError = errors.Join(outputError, err)
					if status.Schedule.Last != nil {
						for _, phase := range []struct {
							name  string
							retry *manager.RetryState
						}{{"certificate", status.Schedule.Last.CertificateRetry}, {"deployment", status.Schedule.Last.DeploymentRetry}} {
							if phase.retry == nil {
								continue
							}
							savedNext := "none"
							if phase.retry.NextRetry != nil {
								savedNext = phase.retry.NextRetry.Format(time.RFC3339Nano)
							}
							_, err := fmt.Fprintf(command.OutOrStdout(), "  %s_retry: attempts=%d result=%s classification=%s saved_next_retry=%s\n",
								phase.name, phase.retry.Attempts, phase.retry.Result, phase.retry.Classification, savedNext)
							outputError = errors.Join(outputError, err)
						}
					}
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
