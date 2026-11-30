package cli

import (
	"github.com/spf13/cobra"

	"lego-manager/internal/manager"
)

func onceCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "once", Short: "Issue or check renewal once, then deploy available certificates", Args: noArguments,
		RunE: func(command *cobra.Command, _ []string) error {
			return runCertificateOperation(command, "once", (*manager.Manager).Once)
		},
	}
	command.Flags().String("name", "", "Select one managed certificate")
	command.Flags().Bool("no-deploy", false, "Skip all Docker initialization and access")
	return command
}
