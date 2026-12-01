package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/tuxsu/lego-docker/internal/manager"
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
			return runCertificateOperation(command, "renew", func(service *manager.Manager, ctx context.Context, name string) error {
				return service.Renew(ctx, name, force)
			})
		},
	}
	command.Flags().String("name", "", "Select one managed certificate")
	command.Flags().Bool("force", false, "Explicitly force renewal of the named certificate")
	command.Flags().Bool("no-deploy", false, "Skip all Docker initialization and access")
	return command
}
