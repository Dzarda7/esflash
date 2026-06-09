package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/Dzarda7/esflash/internal/backend"
	"github.com/Dzarda7/esflash/internal/flasher"
)

type app struct {
	opts      flasher.Options
	resetMode string
}

func Execute() error {
	a := &app{
		opts: flasher.DefaultOptions(backend.DefaultPort()),
	}
	a.resetMode = string(a.opts.ResetMode)
	a.opts.Progress = defaultProgress

	root := a.newRootCommand()
	if err := root.ExecuteContext(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return err
	}
	return nil
}

func (a *app) newRootCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "esflash",
		Short:         "Flash Espressif chips using esp-serial-flasher",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	cmd.PersistentFlags().StringVarP(&a.opts.Port, "port", "p", a.opts.Port, "serial port, for example /dev/ttyUSB0")
	cmd.PersistentFlags().Uint32VarP(&a.opts.AfterBaud, "baud", "b", a.opts.AfterBaud, "baud rate after connecting; use 0 to keep the connect baud")
	cmd.PersistentFlags().Uint32Var(&a.opts.Baud, "connect-baud", a.opts.Baud, "initial ROM connection baud rate")
	cmd.PersistentFlags().BoolVar(&a.opts.NoStub, "no-stub", false, "use ROM bootloader instead of the flasher stub")
	cmd.PersistentFlags().BoolVar(&a.opts.NoCompress, "no-compress", false, "disable compressed flashing for write-flash")
	cmd.PersistentFlags().StringVar(&a.resetMode, "reset-mode", a.resetMode, "reset mode: dtr-rts or none")
	cmd.PersistentFlags().Uint32Var(&a.opts.TimeoutMillis, "timeout", a.opts.TimeoutMillis, "connection sync timeout in milliseconds")
	cmd.PersistentFlags().Int32Var(&a.opts.ConnectAttempts, "connect-attempts", a.opts.ConnectAttempts, "number of connection attempts")

	cmd.AddCommand(
		a.newChipInfoCommand(),
		a.newWriteFlashCommand(),
		a.newReadFlashCommand(),
		a.newEraseFlashCommand(),
		a.newEraseRegionCommand(),
		a.newLoadRAMCommand(),
		a.newResetCommand(),
		a.newReadRegisterCommand(),
		a.newWriteRegisterCommand(),
		a.newCompletionCommand(cmd),
	)

	return cmd
}

func (a *app) getBackend() (flasher.Backend, error) {
	a.opts.ResetMode = flasher.ResetMode(a.resetMode)
	if err := flasher.ValidateResetMode(a.opts.ResetMode); err != nil {
		return nil, err
	}
	if a.opts.Port == "" {
		return nil, fmt.Errorf("serial port is required")
	}
	if a.opts.Baud == 0 {
		return nil, fmt.Errorf("connect baud rate must be greater than zero")
	}
	if a.opts.ConnectAttempts <= 0 {
		return nil, fmt.Errorf("connect attempts must be greater than zero")
	}
	return backend.New(), nil
}

func parseImagePairs(args []string) ([]flasher.Image, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("at least one address/file pair is required")
	}
	if len(args)%2 != 0 {
		return nil, fmt.Errorf("expected address/file pairs")
	}

	images := make([]flasher.Image, 0, len(args)/2)
	for i := 0; i < len(args); i += 2 {
		address, err := flasher.ParseUint32(args[i])
		if err != nil {
			return nil, err
		}
		images = append(images, flasher.Image{
			Address: address,
			Path:    args[i+1],
		})
	}
	return images, nil
}
