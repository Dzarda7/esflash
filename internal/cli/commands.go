package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Dzarda7/esflash/internal/flasher"
)

func (a *app) newChipInfoCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "chip-info",
		Short: "Connect and print target information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			info, err := b.ChipInfo(cmd.Context(), a.opts)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Chip: %s\n", info.TargetName)
			fmt.Fprintf(cmd.OutOrStdout(), "MAC: %02x:%02x:%02x:%02x:%02x:%02x\n",
				info.MAC[0], info.MAC[1], info.MAC[2], info.MAC[3], info.MAC[4], info.MAC[5])
			if info.FlashSizeOK {
				fmt.Fprintf(cmd.OutOrStdout(), "Flash size: %d bytes\n", info.FlashSize)
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Flash size: unavailable")
			}
			if info.SecurityInfoOK {
				fmt.Fprintf(cmd.OutOrStdout(), "Secure boot: %t\n", info.SecurityInfo.SecureBootEnabled)
				fmt.Fprintf(cmd.OutOrStdout(), "Secure download mode: %t\n", info.SecurityInfo.SecureDownloadModeEnabled)
				fmt.Fprintf(cmd.OutOrStdout(), "Flash encryption: %t\n", info.SecurityInfo.FlashEncryptionEnabled)
			}
			return nil
		},
	}
}

func (a *app) newWriteFlashCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "write-flash <address> <file> [<address> <file>...]",
		Short: "Write one or more binary images to flash",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.opts.NoStub && !a.opts.NoCompress {
				return fmt.Errorf("compressed flashing requires the stub; pass --no-compress or remove --no-stub")
			}
			images, err := parseImagePairs(args)
			if err != nil {
				return err
			}
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			return b.WriteFlash(cmd.Context(), a.opts, images)
		},
	}
}

func (a *app) newReadFlashCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "read-flash <address> <size> <output-file>",
		Short: "Read flash contents to a file",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			address, err := flasher.ParseUint32(args[0])
			if err != nil {
				return err
			}
			size, err := flasher.ParseUint32(args[1])
			if err != nil {
				return err
			}
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			return b.ReadFlash(cmd.Context(), a.opts, address, size, args[2])
		},
	}
}

func (a *app) newEraseFlashCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "erase-flash",
		Short: "Erase the whole flash chip",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			return b.EraseFlash(cmd.Context(), a.opts)
		},
	}
}

func (a *app) newEraseRegionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "erase-region <address> <size>",
		Short: "Erase a flash region",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			address, err := flasher.ParseUint32(args[0])
			if err != nil {
				return err
			}
			size, err := flasher.ParseUint32(args[1])
			if err != nil {
				return err
			}
			if err := flasher.ValidateEraseRegion(address, size); err != nil {
				return err
			}
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			return b.EraseRegion(cmd.Context(), a.opts, address, size)
		},
	}
}

func (a *app) newLoadRAMCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "load-ram <image>",
		Short: "Load an ESP image into RAM and run it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			return b.LoadRAM(cmd.Context(), a.opts, args[0])
		},
	}
}

func (a *app) newResetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "reset",
		Short: "Reset the target",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			return b.Reset(cmd.Context(), a.opts)
		},
	}
}

func (a *app) newReadRegisterCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "read-reg <address>",
		Short: "Read a target register",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			address, err := flasher.ParseUint32(args[0])
			if err != nil {
				return err
			}
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			value, err := b.ReadRegister(cmd.Context(), a.opts, address)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "0x%08x\n", value)
			return nil
		},
	}
}

func (a *app) newWriteRegisterCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "write-reg <address> <value>",
		Short: "Write a target register",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			address, err := flasher.ParseUint32(args[0])
			if err != nil {
				return err
			}
			value, err := flasher.ParseUint32(args[1])
			if err != nil {
				return err
			}
			b, err := a.getBackend()
			if err != nil {
				return err
			}
			return b.WriteRegister(cmd.Context(), a.opts, address, value)
		},
	}
}
