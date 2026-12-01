package cli

import (
	"errors"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func deployCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "deploy", Short: "Deploy existing valid certificates without ACME requests", Args: noArguments,
		RunE: func(command *cobra.Command, _ []string) error {
			configuration, err := LoadConfig(command)
			if err != nil {
				return err
			}
			logger, _, err := logging.New(configuration.Logging, command.OutOrStdout(), command.ErrOrStderr(), configuration.Secrets())
			if err != nil {
				return err
			}
			name, _ := command.Flags().GetString("name")
			force, _ := command.Flags().GetBool("force")
			operationError := manager.New(configuration, logger).Deploy(command.Context(), name, force)
			if operationError != nil {
				logger.Named("cli").Error("deployment failed", zap.Error(operationError))
			}
			return businessError("deploy", errors.Join(operationError, logger.Sync()))
		},
	}
	command.Flags().String("name", "", "Select one managed certificate")
	command.Flags().Bool("force", false, "Copy and reload every matching running container")
	return command
}
