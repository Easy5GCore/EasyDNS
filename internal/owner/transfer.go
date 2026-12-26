package owner

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/Easy5GCore/EasyCore-HA/ownerclaim"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
)

// The owner transfer (EasyManager owns every subsystem itself).
//
// Until now the EasyOpen5GS core owned EasyDNS. The core's owner token may
// ask EasyDNS for a transfer code (MakeTransfer); EasyManager claims with
// it (the standard owner claim, spec EasyDNS, the claimer's product
// "easymanager"). The claim makes EasyManager the owner with its own
// service account and token, and turns the core into the delegate: its
// service account keeps its token and gets the role core-delegate, so the
// core keeps generating the DNS plan with no token rotation. A release by
// the manager hands the node back to the delegate.

func productLabel(product string) string {
	switch product {
	case ProductManager:
		return "EasyManager"
	case "easyims":
		return "EasyIMS"
	}
	return "EasyOpen5GS"
}

// ManagerURL is the API URL of the first node of an owning manager (empty
// for any other owner).
func ManagerURL(r *Record) string {
	if r == nil || r.Product != ProductManager || len(r.Nodes) == 0 {
		return ""
	}
	return r.Nodes[0].URL
}

// IsDelegate reports whether the principal is the delegate's service
// account using its token.
func IsDelegate(d *Record, p *auth.Principal) bool {
	return d != nil && p != nil && p.Via == "token" && p.UserID == d.AccountID
}

// MayWriteDelegated reports whether a principal may change area although
// it is not the owner: the delegate may change the appliances and telecom
// DNS (what its DNS plan is built from) and switch the pair over (Make Active,
// an operation and not configuration), nothing else that is owned.
func MayWriteDelegated(d *Record, p *auth.Principal, area Area) bool {
	return (area == AreaSources || area == AreaSwitchover) && IsDelegate(d, p)
}

// Delegate is the previous owner after a transfer (nil: none).
func (s *Service) Delegate(ctx context.Context) (*Record, error) {
	return s.loadDelegate(ctx, s.o.DB)
}

// Role is what a caller learns about itself from GET /owner/role.
type Role struct {
	Role         string `json:"role" enum:"owner,delegate,none,unowned" doc:"owner: the caller's token is the owner's; delegate: it is the previous owner's, kept as a scoped delegate after EasyManager took ownership; none: another caller (a user or another token) on an owned node; unowned: this node has no owner"`
	Owned        bool   `json:"owned"`
	OwnerProduct string `json:"owner_product,omitempty" doc:"The owner's product: easyopen5gs or easymanager"`
	OwnerName    string `json:"owner_name,omitempty"`
	ManagerURL   string `json:"manager_url,omitempty" doc:"The owning EasyManager's URL (absent unless EasyManager owns this node)"`
	// Manages says what the caller may change that is owned.
	Manages []Area `json:"manages" doc:"The owned areas the caller may change (owner: all; delegate: sources only; others: none); the delegate also switches the pair over (operations)"`
	// Operations are the operations besides the areas the caller may do.
	Operations []Area `json:"operations" doc:"The operations (not configuration) the caller may do on an owned node: switchover (Make Active) for the owner and the delegate"`
	// ManagedBy lists the owned areas the caller may not change.
	ManagedBy []Area `json:"managed_by_owner" doc:"The owned areas only the owner changes and the caller does not (network, ha, handover for a delegate)"`
	// TLS is this node's API key, with the staged next one: the channel on which the owner and the delegate learn a key change.
	TLS *RoleTLS `json:"tls,omitempty" required:"false" doc:"This node's API key (spki) and, while a certificate is staged, the next one (next_spki): the owner and the delegate record it before POST /system/tls/activate; the owner then acknowledges it (POST /owner/pins/ack)"`
}

// RoleTLS is the node's API key as announced to its owner and delegate.
type RoleTLS struct {
	SPKI            string `json:"spki" doc:"SHA-256 of the node's API public key (survives the automatic renewals)"`
	NextSPKI        string `json:"next_spki,omitempty" required:"false" doc:"The staged key, not served yet"`
	NextFingerprint string `json:"next_fingerprint,omitempty" required:"false" doc:"SHA-256 of the staged leaf certificate"`
}

// RoleOf says what the principal is on this node.
func (s *Service) RoleOf(ctx context.Context, p *auth.Principal) (*Role, error) {
	rec, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	out := &Role{Role: "unowned", Manages: []Area{}, ManagedBy: []Area{}, Operations: []Area{}}
	if rec == nil {
		return out, nil
	}
	out.Owned, out.OwnerProduct, out.OwnerName, out.ManagerURL = true, rec.Product, rec.Name, ManagerURL(rec)
	del, err := s.loadDelegate(ctx, s.o.DB)
	if err != nil {
		return nil, err
	}
	out.Role = "none"
	switch {
	case MayWriteOwned(rec, p):
		out.Role = "owner"
		out.Manages = append(out.Manages, Areas...)
		out.Operations = append(out.Operations, DelegateOperations...)
	case IsDelegate(del, p):
		out.Role = "delegate"
		out.Operations = append(out.Operations, DelegateOperations...)
		for _, a := range Areas {
			if MayWriteDelegated(del, p, a) {
				out.Manages = append(out.Manages, a)
			} else {
				out.ManagedBy = append(out.ManagedBy, a)
			}
		}
	default:
		out.ManagedBy = append(out.ManagedBy, Areas...)
	}
	return out, nil
}

// checkTransfer refuses a hello or claim that does not fit the open code:
// a code made by a transfer names the product that may claim it and the
// owner that made it, and works only while that owner still owns the node.
func checkTransfer(rec *Record, toProduct, fromInstance, claimerProduct string) error {
	if toProduct == "" {
		return nil
	}
	if rec == nil || rec.InstanceID != fromInstance {
		return fmt.Errorf("%w: the owner that made this transfer code no longer owns the node: make a new one", ErrInvalid)
	}
	if claimerProduct != toProduct {
		return fmt.Errorf("%w: this code is a transfer to %s, not to %s", ErrInvalid, productLabel(toProduct), productLabel(claimerProduct))
	}
	return nil
}

// MakeTransfer makes a transfer code for toProduct (only "easymanager"):
// the current owner, whose token the caller holds, hands the node over
// when that product claims with the code. One use, valid one hour; it
// replaces the open code. The current owner stays the owner until the
// claim, then becomes the delegate.
func (s *Service) MakeTransfer(ctx context.Context, toProduct string, addr netip.AddrPort, fingerprint string, actor audit.Actor) (*NewCode, error) {
	if toProduct != ProductManager {
		return nil, fmt.Errorf("%w: to_product is %q", ErrInvalid, ProductManager)
	}
	if fingerprint == "" {
		return nil, ErrNoTLS
	}
	if !addr.IsValid() || addr.Addr().IsUnspecified() || addr.Port() == 0 {
		return nil, ErrAddress
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrNotOwned
	}
	del, err := s.loadDelegate(ctx, s.o.DB)
	if err != nil {
		return nil, err
	}
	if rec.Product == toProduct || del != nil {
		return nil, ErrTransfer
	}
	o, err := ownerclaim.EasyDNS.NewOffer(netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port()), fingerprint, s.now(), s.o.CodeTTL)
	if err != nil {
		return nil, err
	}
	if err := s.putOfferFor(ctx, o, actor.Name, toProduct, rec.InstanceID); err != nil {
		return nil, err
	}
	s.audit(ctx, audit.Entry{Actor: actor, Action: "owner.transfer_code", TargetType: "owner_code", TargetID: o.ID,
		Details: map[string]any{"to": toProduct, "from": rec.Name, "address": o.Address, "fingerprint": o.Fingerprint, "expires_at": o.Expires}})
	ci := s.codeInfo(o, actor.Name)
	ci.TransferTo = toProduct
	return &NewCode{Code: o.Code(), Info: *ci}, nil
}

// transferOwner makes the claiming manager r the owner and the previous
// owner prev the delegate: a new account and token for the manager, the
// previous account moved to the role core-delegate (its token unchanged),
// the owner row replaced and the delegate row written.
func (s *Service) transferOwner(ctx context.Context, prev, r *Record) (*auth.CreatedToken, error) {
	id, tok, err := s.newOwnerAccount(ctx, r)
	if err != nil {
		return nil, err
	}
	undo := func() { _ = s.o.Accounts.DeleteServiceAccount(ctx, id) }
	if err := s.o.Accounts.SetServiceAccountRoles(ctx, prev.AccountID, []string{auth.RoleCoreDelegate}); err != nil {
		undo()
		return nil, err
	}
	redo := func() { _ = s.o.Accounts.SetServiceAccountRoles(ctx, prev.AccountID, []string{auth.RoleOwner}); undo() }
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		redo()
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM owner WHERE id = 1`); err != nil {
		redo()
		return nil, err
	}
	d := *prev
	if err := insertRecordInto(ctx, tx, "owner_delegate", &d); err != nil {
		redo()
		return nil, err
	}
	if err := insertRecordInto(ctx, tx, "owner", r); err != nil {
		redo()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		redo()
		return nil, err
	}
	_ = s.o.Accounts.SetServiceAccountDescription(ctx, prev.AccountID,
		"EasyOpen5GS "+prev.Name+": delegate of EasyManager "+r.Name+" (the DNS plan only); made by an owner transfer")
	return tok, nil
}

// handBack returns the node to the delegate: it becomes the owner again
// (same account, same token, role owner) and the manager goes.
func (s *Service) handBack(ctx context.Context, mgr, del *Record) error {
	if err := s.o.Accounts.SetServiceAccountRoles(ctx, del.AccountID, []string{auth.RoleOwner}); err != nil {
		return err
	}
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM owner WHERE id = 1`); err != nil {
		return err
	}
	if err := s.deleteDelegate(ctx, tx); err != nil {
		return err
	}
	o := *del
	o.UpdatedAt = s.now()
	if err := insertRecordInto(ctx, tx, "owner", &o); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		_ = s.o.Accounts.SetServiceAccountRoles(ctx, del.AccountID, []string{auth.RoleCoreDelegate})
		return err
	}
	_ = s.o.Accounts.SetServiceAccountDescription(ctx, del.AccountID, describe(del))
	if err := s.o.Accounts.DeleteServiceAccount(ctx, mgr.AccountID); err != nil && !errors.Is(err, auth.ErrNotFound) {
		return err
	}
	return nil
}
