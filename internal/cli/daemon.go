package cli

import (
	"errors"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/manager"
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
			logger, level, err := logging.New(configuration.Logging, command.OutOrStdout(), command.ErrOrStderr(), configuration.Secrets())
			if err != nil {
				return err
			}
			stopControl := logging.WatchLevel(command.Context(), logger.Named("cli"), level, func() (string, error) {
				return config.LoadLogLevel(command.Flag("config").Value.String(), command.Flag("log-level").Value.String())
			}, nil)
			defer stopControl()
			name, _ := command.Flags().GetString("name")
			operationError := manager.New(configuration, logger).Daemon(command.Context(), name, nil)
			stopControl()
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
