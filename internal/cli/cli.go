package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"keybox/core"
	"keybox/internal/release"

	"filippo.io/age"
)

const usage = `Usage: keybox <command> [options]

Commands:
  keygen     Generate an X25519 key pair
  keyexport  Export public keys or copy a private key file
  encrypt    Encrypt using public keys or a passphrase
  decrypt    Decrypt using private keys or a passphrase
  inspect    Show unauthenticated age format information

Use keybox <command> -h for command options.
`

type application struct {
	stdin  io.Reader
	stdout io.Writer
}

func Run(args []string, stdin io.Reader, stdout io.Writer) error {
	return application{stdin: stdin, stdout: stdout}.run(args)
}

func (a application) run(args []string) error {
	if len(args) == 0 {
		return a.showUsage()
	}
	command, args := args[0], args[1:]
	var err error
	switch command {
	case "keygen":
		err = a.keygen(args)
	case "keyexport":
		err = a.keyexport(args)
	case "encrypt":
		err = a.encrypt(args)
	case "decrypt":
		err = a.decrypt(args)
	case "inspect":
		err = a.inspect(args)
	case "version", "--version":
		if len(args) != 0 {
			return errors.New("version takes no arguments")
		}
		if _, err := fmt.Fprintln(a.stdout, release.Version()); err != nil {
			return core.ErrWriteOutput
		}
		return nil
	case "help", "-h", "--help":
		return a.showUsage()
	default:
		return errors.New("unknown command (see keybox -h)")
	}
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

func (a application) showUsage() error {
	if _, err := io.WriteString(a.stdout, usage); err != nil {
		return core.ErrWriteOutput
	}
	return nil
}

type repeated []string

func (r *repeated) String() string { return "" }
func (r *repeated) Set(value string) error {
	*r = append(*r, value)
	return nil
}

func commandFlags(command, arguments string) *flag.FlagSet {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	// The standard parser can include untrusted flag names and values in errors.
	flags.SetOutput(io.Discard)
	flags.Usage = func() {
		fmt.Fprintf(flags.Output(), "Usage: keybox %s %s\n", command, arguments)
		flags.PrintDefaults()
	}
	return flags
}

func (a application) parse(flags *flag.FlagSet, args []string, maxPositionals int) error {
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(a.stdout)
			flags.Usage()
			return flag.ErrHelp
		}
		return fmt.Errorf("invalid options (see keybox %s -h)", flags.Name())
	}
	if flags.NArg() > maxPositionals {
		return fmt.Errorf("unexpected positional arguments (see keybox %s -h)", flags.Name())
	}
	return nil
}

type outputOptions struct {
	path  string
	force bool
}

func (o *outputOptions) bind(flags *flag.FlagSet, defaultPath string) {
	flags.StringVar(&o.path, "o", defaultPath, "output file (use - for stdout when allowed)")
	flags.BoolVar(&o.force, "force", false, "replace an existing output file")
}

func (a application) keygen(args []string) error {
	flags := commandFlags("keygen", "-o PRIVATE_KEY [options]")
	var output outputOptions
	output.bind(flags, "")
	if err := a.parse(flags, args, 0); err != nil {
		return err
	}
	if output.path == "" || output.path == "-" {
		return errors.New("keygen requires -o with a private key file path")
	}

	identity, err := core.GenerateIdentity()
	if err != nil {
		return err
	}
	err = writeFile(output, func(dst io.Writer) error {
		return core.WriteIdentity(dst, identity)
	})
	if err != nil {
		return err
	}
	return core.WriteRecipient(a.stdout, identity.Recipient())
}

func (a application) keyexport(args []string) error {
	flags := commandFlags("keyexport", "-i PRIVATE_KEY [options]")
	identityPath := flags.String("i", "", "read a standard age private key file")
	private := flags.Bool("private", false, "export the private keys to a file")
	var output outputOptions
	output.bind(flags, "-")
	if err := a.parse(flags, args, 0); err != nil {
		return err
	}
	if *identityPath == "" {
		return errors.New("keyexport requires -i with a private key file path")
	}
	if *private && (output.path == "" || output.path == "-") {
		return errors.New("private key export requires -o with a file path")
	}

	keys, err := readKeyFile(*identityPath, core.ReadIdentities)
	if err != nil {
		return err
	}
	return a.writeOutput(output, false, func(dst io.Writer) error {
		for _, key := range keys {
			var err error
			if *private {
				err = core.WriteIdentity(dst, key)
			} else {
				err = core.WriteRecipient(dst, key.Recipient())
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (a application) encrypt(args []string) error {
	flags := commandFlags("encrypt", "[options] [INPUT]")
	passphrase := flags.Bool("passphrase", false, "prompt for a passphrase and its confirmation")
	armored := flags.Bool("armor", false, "write ASCII Armor")
	self := flags.String("self", "", "add your own public key from a file")
	var keyStrings, keyFiles repeated
	flags.Var(&keyStrings, "r", "recipient public key (repeatable)")
	flags.Var(&keyFiles, "R", "file of recipient public keys (repeatable)")
	var output outputOptions
	output.bind(flags, "-")
	if err := a.parse(flags, args, 1); err != nil {
		return err
	}

	if *passphrase && (len(keyStrings) != 0 || len(keyFiles) != 0 || *self != "") {
		return errors.New("--passphrase cannot be combined with -r, -R, or --self")
	}
	return a.withInput(flags.Arg(0), func(src io.Reader) error {
		if *passphrase {
			password, err := promptPassphrase(true)
			if err != nil {
				return err
			}
			defer clear(password)
			return a.writeOutput(output, false, func(dst io.Writer) error {
				return core.EncryptWithPassphrase(dst, src, *armored, password)
			})
		}
		recipients, err := loadRecipients(keyStrings, keyFiles, *self)
		if err != nil {
			return err
		}
		return a.writeOutput(output, false, func(dst io.Writer) error {
			return core.EncryptToRecipients(dst, src, *armored, recipients...)
		})
	})
}

func loadRecipients(keyStrings, keyFiles []string, self string) ([]*age.X25519Recipient, error) {
	var recipients []*age.X25519Recipient
	for _, value := range keyStrings {
		key, err := core.ParseRecipient(value)
		if err != nil {
			return nil, err
		}
		recipients = append(recipients, key)
	}
	for _, path := range keyFiles {
		keys, err := readKeyFile(path, core.ReadRecipients)
		if err != nil {
			return nil, err
		}
		recipients = append(recipients, keys...)
	}
	if self != "" {
		keys, err := readKeyFile(self, core.ReadRecipients)
		if err != nil {
			return nil, err
		}
		if len(keys) != 1 {
			return nil, errors.New("--self requires a file containing one X25519 public key")
		}
		recipients = append(recipients, keys[0])
	}
	if len(recipients) == 0 {
		return nil, core.ErrNoRecipients
	}
	return recipients, nil
}

func (a application) decrypt(args []string) error {
	flags := commandFlags("decrypt", "[options] [INPUT]")
	passphrase := flags.Bool("passphrase", false, "prompt for a passphrase")
	var keyFiles repeated
	flags.Var(&keyFiles, "i", "private key file (repeatable)")
	var output outputOptions
	output.bind(flags, "-")
	if err := a.parse(flags, args, 1); err != nil {
		return err
	}
	if *passphrase && len(keyFiles) != 0 {
		return errors.New("--passphrase cannot be combined with -i")
	}
	if !*passphrase && len(keyFiles) == 0 {
		return errors.New("choose -i with a private key file or --passphrase")
	}

	return a.withInput(flags.Arg(0), func(src io.Reader) error {
		if *passphrase {
			password, err := promptPassphrase(false)
			if err != nil {
				return err
			}
			defer clear(password)
			return a.writeOutput(output, true, func(dst io.Writer) error {
				return core.DecryptWithPassphrase(dst, src, password)
			})
		}
		var identities []*age.X25519Identity
		for _, path := range keyFiles {
			keys, err := readKeyFile(path, core.ReadIdentities)
			if err != nil {
				return err
			}
			identities = append(identities, keys...)
		}
		return a.writeOutput(output, true, func(dst io.Writer) error {
			return core.DecryptWithIdentities(dst, src, identities...)
		})
	})
}

func (a application) inspect(args []string) error {
	flags := commandFlags("inspect", "[INPUT]")
	if err := a.parse(flags, args, 1); err != nil {
		return err
	}
	return a.withInput(flags.Arg(0), func(src io.Reader) error {
		info, err := core.Inspect(src)
		if err != nil {
			return err
		}
		encoding := "binary"
		if info.Armored {
			encoding = "ASCII Armor"
		}
		_, err = fmt.Fprintf(a.stdout,
			"Format: %s\nEncoding: %s\nRecipients: X25519=%d scrypt=%d other=%d\n"+
				"Header information only (unauthenticated).\n",
			info.Version, encoding, info.X25519Recipients, info.ScryptRecipients, info.OtherRecipients)
		if err != nil {
			return core.ErrWriteOutput
		}
		return nil
	})
}

func (a application) withInput(path string, read func(io.Reader) error) error {
	if path == "" || path == "-" {
		return read(a.stdin)
	}
	file, err := os.Open(path)
	if err != nil {
		return errors.New("could not open input file")
	}
	defer file.Close()
	return read(file)
}

func readKeyFile[T any](path string, parseKeys func(io.Reader) ([]T, error)) ([]T, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("could not open key file")
	}
	defer file.Close()
	return parseKeys(file)
}
