package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/Easy5GCore/EasyDNS/internal/appconfig"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
	"github.com/Easy5GCore/EasyDNS/internal/owner"
	"github.com/Easy5GCore/EasyDNS/internal/secrets"
)

const ownerUsage = "usage: easydnsctl owner <status | code [--json] [--address IP[:PORT]] | release [--confirm NAME]>"

func ownerCmd(ctx context.Context, cfg appconfig.Config, d *sql.DB, args []string) error {
	if len(args) > 0 && args[0] == "code" {
		return ownerCodeCmd(ctx, cfg, d, args, os.Stdout)
	}
	kek, err := secrets.LoadKEK(cfg.Secrets.KEKCredential, cfg.Secrets.KEKFile)
	if err != nil {
		return fmt.Errorf("load key-encryption key: %w", err)
	}
	box, err := secrets.New(kek)
	if err != nil {
		return err
	}
	svc := owner.New(owner.Options{DB: d, Box: box, Accounts: auth.NewService(d, box, cfg.Auth), Audit: audit.New(d)})
	actor := audit.Actor{Type: "system", Name: "easydnsctl"}
	if u := os.Getenv("SUDO_USER"); u != "" {
		actor.Name = "easydnsctl (" + u + ")"
	}
	return ownerRun(ctx, svc, args, actor, os.Stdin, os.Stdout, term.IsTerminal(int(os.Stdin.Fd())))
}

// ownerRun runs an owner subcommand: status, or release (the emergency
// path: the owning EasyOpen5GS is not told, so release it there too).
// Release asks for the owner's name on a terminal, or takes --confirm.
func ownerRun(ctx context.Context, svc *owner.Service, args []string, actor audit.Actor, in io.Reader, out io.Writer, tty bool) error {
	if len(args) == 0 {
		return errors.New(ownerUsage)
	}
	switch args[0] {
	case "status":
		st, err := svc.Status(ctx)
		if err != nil {
			return err
		}
		if st.Owner == nil {
			fmt.Fprintln(out, "Standalone: no EasyOpen5GS or EasyManager owns this node.")
		} else {
			o := st.Owner
			label := "EasyOpen5GS"
			if o.Product == owner.ProductManager {
				label = "EasyManager"
			}
			fmt.Fprintf(out, "Managed by %s %s (instance %s), claimed %s from %s.\n", label, o.Name, o.InstanceID,
				o.ClaimedAt.Format("2006-01-02 15:04:05 MST"), o.ClaimedFrom)
			if d := st.Delegate; d != nil {
				fmt.Fprintf(out, "  delegate: EasyOpen5GS %s (role core-delegate: the DNS plan and the appliances and telecom DNS only; a release by %s hands the node back to it)\n", d.Name, label)
			}
			for _, n := range o.Nodes {
				fmt.Fprintf(out, "  core node %s %s (certificate %s)\n", n.Name, n.URL, n.Fingerprint)
			}
			calls := "anywhere"
			if len(o.CallerAddresses) > 0 {
				calls = strings.Join(o.CallerAddresses, ", ")
			}
			fmt.Fprintf(out, "  owner token edns_%s_... (service account %s), usable from %s\n", o.TokenPrefix, o.Account, calls)
			fmt.Fprintf(out, "  owned areas: %s\n", strings.Join(areaNames(st.Areas), ", "))
		}
		if c := st.Code; c != nil {
			fmt.Fprintf(out, "Owner code %s: %s, for %s, expires %s.\n", c.ID, c.State, c.Address, c.ExpiresAt.Format("2006-01-02 15:04:05 MST"))
		}
		return nil
	case "release":
		confirm := ""
		switch {
		case len(args) == 3 && args[1] == "--confirm":
			confirm = args[2]
		case len(args) != 1:
			return errors.New(ownerUsage)
		}
		rec, err := svc.Current(ctx)
		if err != nil {
			return err
		}
		if rec == nil {
			return errors.New("no EasyOpen5GS or EasyManager owns this node")
		}
		if confirm == "" {
			if !tty {
				return errors.New("no terminal to confirm on: use --confirm NAME (the owner's name)")
			}
			fmt.Fprintf(out, "This ends the ownership by EasyOpen5GS %s here; it is not told (release it there too, or it keeps trying).\n", rec.Name)
			fmt.Fprint(out, "Every setting stays. Type the owner's name to confirm: ")
			line, _ := bufio.NewReader(in).ReadString('\n')
			confirm = strings.TrimSpace(line)
		}
		if confirm != rec.Name {
			return errors.New("the name does not match: nothing was changed")
		}
		if _, err := svc.Release(ctx, "cli", actor); err != nil {
			return err
		}
		fmt.Fprintf(out, "Released: EasyDNS runs standalone; the owner's service account %s and its token are gone (and the delegate's, if the node was transferred). Every setting stays.\n", rec.Account)
		return nil
	}
	return errors.New(ownerUsage)
}

func areaNames(as []owner.Area) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = string(a)
	}
	return out
}
