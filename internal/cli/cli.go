package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/manager"
	"github.com/tuxsu/lego-docker/internal/version"
)

func NewCommand() *cobra.Command {
	root := &cobra.Command{
		Use: "lego-manager", Short: "Manage and deploy TLS certificates with the official Lego CLI",
		SilenceErrors: true, SilenceUsage: true, Args: noArguments,
	}
	once := onceCommand()
	root.RunE = once.RunE
	root.Flags().String("name", "", "Select one managed certificate")
	root.Flags().Bool("no-deploy", false, "Skip all Docker initialization and access")
	root.AddCommand(once)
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
	issue := &cobra.Command{
		Use: "issue", Short: "Issue missing certificates and recover valid materials", Args: noArguments,
		RunE: func(command *cobra.Command, _ []string) error {
			return runCertificateOperation(command, "issue", (*manager.Manager).Issue)
		},
	}
	issue.Flags().String("name", "", "Select one managed certificate")
	issue.Flags().Bool("no-deploy", false, "Skip all Docker initialization and access")
	root.AddCommand(issue)
	root.AddCommand(renewCommand())
	root.AddCommand(statusCommand())
	root.AddCommand(deployCommand())
	root.AddCommand(daemonCommand())
	root.AddCommand(&cobra.Command{
		Use: "hook", Short: "Record internal Lego hook metadata", Hidden: true, Args: noArguments,
		RunE: func(_ *cobra.Command, _ []string) error { return businessError("hook", manager.RecordHook()) },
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

func runCertificateOperation(command *cobra.Command, operation string, execute func(*manager.Manager, context.Context, string) error) error {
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
	operationError := execute(service, command.Context(), name)
	if !noDeploy {
		operationError = errors.Join(operationError, service.Deploy(command.Context(), name, false))
	}
	if operationError != nil {
		logger.Named("cli").Error(operation+" failed", zap.Error(operationError))
	}
	return businessError(operation, errors.Join(operationError, logger.Sync()))
}

type reportedError struct {
	message string
	cause   error
}

func (err *reportedError) Error() string { return err.message }
func (err *reportedError) Unwrap() error { return err.cause }

func businessError(operation string, cause error) error {
	if cause == nil {
		return nil
	}
	return &reportedError{message: operation + " failed", cause: cause}
}

type configurationError struct{ cause error }

func (err *configurationError) Error() string { return err.cause.Error() }
func (err *configurationError) Unwrap() error { return err.cause }

func LoadConfig(command *cobra.Command) (*config.Config, error) {
	values := make(map[string]string, 4)
	for _, name := range []string{"config", "data-dir", "log-level", "log-format"} {
		flag := command.Flag(name)
		if flag != nil {
			if flag.Changed && flag.Value.String() == "" {
				return nil, &configurationError{cause: fmt.Errorf("explicit flag values must not be empty")}
			}
			values[name] = flag.Value.String()
		}
	}
	configuration, err := config.Load(values["config"], config.Overrides{
		DataDir: values["data-dir"], LogLevel: values["log-level"], LogFormat: values["log-format"],
	})
	if err != nil {
		return nil, &configurationError{cause: err}
	}
	return configuration, nil
}

func Execute(ctx context.Context, arguments []string, stdout, stderr io.Writer) int {
	done := make(chan int, 1)
	go func() { done <- execute(ctx, arguments, stdout, stderr) }()
	select {
	case code := <-done:
		return code
	case <-ctx.Done():
	}
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case code := <-done:
		return code
	case <-timer.C:
		reported := make(chan struct{})
		go func() {
			_, _ = fmt.Fprintln(stderr, "error: shutdown exceeded 30s; unfinished work was not flushed")
			close(reported)
		}()
		timer.Reset(100 * time.Millisecond)
		select {
		case <-reported:
		case <-timer.C:
		}
		return 1
	}
}

func execute(ctx context.Context, arguments []string, stdout, stderr io.Writer) int {
	command := NewCommand()
	command.SetArgs(arguments)
	command.SetOut(stdout)
	command.SetErr(stderr)
	if err := command.ExecuteContext(ctx); err != nil {
		var permanent *configurationError
		var reported *reportedError
		message := "command failed"
		if errors.As(err, &permanent) {
			message = permanent.Error()
		} else if errors.As(err, &reported) {
			message = reported.Error()
		}
		_, _ = fmt.Fprintln(stderr, "error:", message)
		if permanent != nil || errors.Is(err, manager.ErrPermanent) {
			return 78
		}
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
