package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"lego-manager/internal/logging"
	"lego-manager/internal/manager"
)

func renewCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "renew", Short: "Check renewal of existing certificates", Args: noArguments,
		RunE: func(command *cobra.Command, _ []string) error {
			name, _ := command.Flags().GetString("name")
			force, _ := command.Flags().GetBool("force")
			if force && name == "" {
				return fmt.Errorf("renew --force requires --name")
			}
			configuration, err := LoadConfig(command)
			if err != nil {
				return err
			}
			noDeploy, _ := command.Flags().GetBool("no-deploy")
			logger, _, err := logging.New(configuration.Logging, command.OutOrStdout(), command.ErrOrStderr(), configuration.Secrets())
			if err != nil {
				return err
			}
			service := manager.New(configuration, logger)
			operationError := service.Renew(command.Context(), name, force)
			if !noDeploy {
				operationError = errors.Join(operationError, service.Deploy(command.Context(), name, false))
			}
			if operationError != nil {
				logger.Named("cli").Error("renew failed", zap.Error(operationError))
			}
			return businessError("renew", errors.Join(operationError, logger.Sync()))
		},
	}
	command.Flags().String("name", "", "Select one managed certificate")
	command.Flags().Bool("force", false, "Explicitly force renewal of the named certificate")
	command.Flags().Bool("no-deploy", false, "Skip all Docker initialization and access")
	return command
}
