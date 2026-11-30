package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"lego-manager/internal/config"
	"lego-manager/internal/logging"
	"lego-manager/internal/version"
)

func NewCommand() *cobra.Command {
	root := &cobra.Command{
		Use: "lego-manager", Short: "Manage and deploy TLS certificates with the official Lego CLI",
		SilenceErrors: true, SilenceUsage: true, Args: noArguments,
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, _ error) error {
		return fmt.Errorf("invalid command flag or value")
	})
	flags := root.PersistentFlags()
	flags.String("config", "", "Configuration file (CONFIG_FILE, then /config/config.yaml)")
	flags.String("data-dir", "", "Data directory (DATA_DIR, then storage.path)")
	flags.String("log-level", "", "Log level (LOG_LEVEL, then logging.level)")
	flags.String("log-format", "", "Log format: console, text, json (LOG_FORMAT, then logging.format)")
	root.AddCommand(&cobra.Command{
		Use: "validate", Short: "Validate configuration and report effective startup settings without changing data",
		Args: noArguments,
		RunE: func(command *cobra.Command, _ []string) error {
			configuration, err := LoadConfig(command)
			if err != nil {
				return err
			}
			logger, _, err := logging.New(configuration.Logging, command.OutOrStdout(), command.ErrOrStderr(), configuration.Secrets())
			if err != nil {
				return err
			}
			logger.Named("cli").Info("configuration valid",
				zap.String("operation", "validate"), zap.Int("certificates", len(configuration.Certificates)),
				zap.String("data_dir", configuration.Storage.Path), zap.String("timezone", configuration.Timezone),
				zap.String("docker_host", configuration.Docker.Host), zap.Bool("docker_enabled", configuration.Docker.Enabled),
				zap.String("log_level", configuration.Logging.Level), zap.String("log_format", configuration.Logging.Format),
			)
			return logger.Sync()
		},
	})
	root.AddCommand(&cobra.Command{
		Use: "version", Short: "Print Manager, Lego, and Go build information", Args: noArguments,
		RunE: func(command *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(command.OutOrStdout(), version.String())
			return err
		},
	})
	return root
}

func LoadConfig(command *cobra.Command) (*config.Config, error) {
	values := make(map[string]string, 4)
	for _, name := range []string{"config", "data-dir", "log-level", "log-format"} {
		flag := command.Flag(name)
		if flag != nil {
			if flag.Changed && flag.Value.String() == "" {
				return nil, fmt.Errorf("explicit flag values must not be empty")
			}
			values[name] = flag.Value.String()
		}
	}
	return config.Load(values["config"], config.Overrides{
		DataDir: values["data-dir"], LogLevel: values["log-level"], LogFormat: values["log-format"],
	})
}

func Execute(ctx context.Context, arguments []string, stdout, stderr io.Writer) int {
	command := NewCommand()
	command.SetArgs(arguments)
	command.SetOut(stdout)
	command.SetErr(stderr)
	if err := command.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

func noArguments(_ *cobra.Command, arguments []string) error {
	if len(arguments) != 0 {
		return fmt.Errorf("unexpected command arguments")
	}
	return nil
}
