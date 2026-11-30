package cli

import (
	"errors"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"lego-manager/internal/logging"
	"lego-manager/internal/manager"
)

func daemonCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "daemon", Short: "Manage certificates continuously on their configured schedules", Args: noArguments,
		RunE: func(command *cobra.Command, _ []string) error {
			configuration, err := LoadConfig(command)
			if err != nil {
				return err
			}
			noDeploy, _ := command.Flags().GetBool("no-deploy")
			if noDeploy {
				configuration.Docker.Enabled = false
			}
			logger, _, err := logging.New(configuration.Logging, command.OutOrStdout(), command.ErrOrStderr(), configuration.Secrets())
			if err != nil {
				return err
			}
			name, _ := command.Flags().GetString("name")
			operationError := manager.New(configuration, logger).Daemon(command.Context(), name, nil)
			if operationError != nil {
				logger.Named("cli").Error("daemon failed", zap.Error(operationError))
			}
			return businessError("daemon", errors.Join(operationError, logger.Sync()))
		},
	}
	command.Flags().String("name", "", "Select one managed certificate")
	command.Flags().Bool("no-deploy", false, "Skip all Docker initialization and access")
	return command
}
