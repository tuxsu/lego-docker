package cli

import (
	"errors"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"lego-manager/internal/logging"
	"lego-manager/internal/manager"
)

func onceCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "once", Short: "Issue or check renewal once, then deploy available certificates", Args: noArguments,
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
			noDeploy, _ := command.Flags().GetBool("no-deploy")
			service := manager.New(configuration, logger)
			operationError := service.Once(command.Context(), name)
			if !noDeploy {
				operationError = errors.Join(operationError, service.Deploy(command.Context(), name, false))
			}
			if operationError != nil {
				logger.Named("cli").Error("once failed", zap.Error(operationError))
			}
			return businessError("once", errors.Join(operationError, logger.Sync()))
		},
	}
	command.Flags().String("name", "", "Select one managed certificate")
	command.Flags().Bool("no-deploy", false, "Skip all Docker initialization and access")
	return command
}
