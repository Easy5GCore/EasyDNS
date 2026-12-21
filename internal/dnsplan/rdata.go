package dnsplan

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// Types are the record types the plan holds, in zone file order after SOA
// and NS (by type code).
var Types = []string{"A", "NS", "CNAME", "SOA", "PTR", "MX", "TXT", "AAAA", "SRV", "NAPTR", "DS", "DNSKEY", "TLSA", "CAA"}

var typeCode = map[string]int{
	"A": 1, "NS": 2, "CNAME": 5, "SOA": 6, "PTR": 12, "MX": 15, "TXT": 16, "AAAA": 28,
	"SRV": 33, "NAPTR": 35, "DS": 43, "DNSKEY": 48, "TLSA": 52, "CAA": 257,
}

// KnownType reports whether the plan holds records of type t.
func KnownType(t string) bool { _, ok := typeCode[t]; return ok }

// token is one presentation token of rdata.
type token struct {
	text   string // as written (quotes kept)
	quoted bool
}

// tokenize splits rdata into whitespace-separated tokens; a quoted
// character-string is one token, with its backslash escapes kept.
func tokenize(s string) ([]token, error) {
	var out []token
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			i++
		case c == '\n' || c == '\r':
			return nil, errors.New("record data is one line")
		case c == '(' || c == ')':
			return nil, errors.New("record data is one line, without parentheses")
		case c == ';':
			return nil, errors.New(`";" starts a comment in a zone file: quote it ("...") or escape it (\;)`)
		case c == '"':
			j := i + 1
			for ; j < len(s); j++ {
				if s[j] == '\\' {
					j++
					continue
				}
				if s[j] == '"' {
					break
				}
				if s[j] == '\n' || s[j] == '\r' {
					return nil, errors.New("record data is one line")
				}
			}
			if j >= len(s) {
				return nil, errors.New("a quoted string is not closed")
			}
			out = append(out, token{text: s[i : j+1], quoted: true})
			i = j + 1
		default:
			j := i
			for ; j < len(s); j++ {
				if s[j] == '\\' {
					j++
					continue
				}
				if s[j] == ' ' || s[j] == '\t' || s[j] == '"' || s[j] == '(' || s[j] == ')' || s[j] == ';' || s[j] == '\n' || s[j] == '\r' {
					break
				}
			}
			if j > len(s) {
				j = len(s)
			}
			out = append(out, token{text: s[i:j]})
			i = j
		}
	}
	return out, nil
}

// charString decodes a character-string token (quoted or not) and checks
// its escapes; the result is its bytes.
func charString(t token) (string, error) {
	s := t.text
	if t.quoted {
		s = s[1 : len(s)-1]
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f {
			return "", errors.New("control characters must be escaped (\\DDD)")
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		if i+1 >= len(s) {
			return "", errors.New("a backslash ends the string")
		}
		if isDigit(s[i+1]) {
			if i+3 >= len(s) || !isDigit(s[i+2]) || !isDigit(s[i+3]) {
				return "", errors.New(`\DDD escapes take three digits`)
			}
			n, _ := strconv.Atoi(s[i+1 : i+4])
			if n > 255 {
				return "", fmt.Errorf(`\%s is not a byte`, s[i+1:i+4])
			}
			b.WriteByte(byte(n))
			i += 3
			continue
		}
		b.WriteByte(s[i+1])
		i++
	}
	return b.String(), nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func uintField(s string, bits int, what string) (uint64, error) {
	n, err := strconv.ParseUint(s, 10, bits)
	if err != nil {
		return 0, fmt.Errorf("%s %q is not a number from 0 to %d", what, s, uint64(1)<<bits-1)
	}
	return n, nil
}

func nameField(s, what string) error {
	if p := fqdnProblem(s); p != "" {
		return fmt.Errorf("%s %q: %s", what, s, p)
	}
	return nil
}

func targetField(s, what string) error {
	if s == "." {
		return nil
	}
	return nameField(s, what)
}

var (
	reCAATag   = regexp.MustCompile(`^[A-Za-z0-9]{1,15}$`)
	reNAPTRFlg = regexp.MustCompile(`^[A-Za-z0-9]*$`)
)

// CheckRData checks the rdata of one record of type typ in canonical
// presentation form: names fully qualified, one line.
func CheckRData(typ, data string) error {
	if !KnownType(typ) {
		return fmt.Errorf("EasyDNS holds no %s records", typ)
	}
	ts, err := tokenize(data)
	if err != nil {
		return err
	}
	if len(ts) == 0 {
		return errors.New("the record data is empty")
	}
	need := func(n int, form string) error {
		if len(ts) != n {
			return fmt.Errorf("%s data is %s", typ, form)
		}
		return nil
	}
	atLeast := func(n int, form string) error {
		if len(ts) < n {
			return fmt.Errorf("%s data is %s", typ, form)
		}
		return nil
	}
	plain := func(idx ...int) error {
		for _, i := range idx {
			if ts[i].quoted {
				return fmt.Errorf("%s data field %d is written without quotes", typ, i+1)
			}
		}
		return nil
	}
	switch typ {
	case "A", "AAAA":
		if err := need(1, "one address"); err != nil {
			return err
		}
		a, err := netip.ParseAddr(ts[0].text)
		if err != nil || ts[0].quoted || a.Zone() != "" || (typ == "A") != a.Is4() {
			if typ == "A" {
				return fmt.Errorf("%q is not an IPv4 address", ts[0].text)
			}
			return fmt.Errorf("%q is not an IPv6 address", ts[0].text)
		}
	case "CNAME", "PTR", "NS":
		if err := need(1, "one fully qualified name"); err != nil {
			return err
		}
		if err := plain(0); err != nil {
			return err
		}
		return nameField(ts[0].text, "the name")
	case "MX":
		if err := need(2, "<preference> <exchange>"); err != nil {
			return err
		}
		if err := plain(0, 1); err != nil {
			return err
		}
		if _, err := uintField(ts[0].text, 16, "the preference"); err != nil {
			return err
		}
		return targetField(ts[1].text, "the exchange")
	case "TXT":
		for _, t := range ts {
			s, err := charString(t)
			if err != nil {
				return err
			}
			if len(s) > 255 {
				return errors.New("each TXT string holds 255 bytes at most: split longer text into several quoted strings")
			}
		}
	case "SRV":
		if err := need(4, "<priority> <weight> <port> <target>"); err != nil {
			return err
		}
		if err := plain(0, 1, 2, 3); err != nil {
			return err
		}
		for i, w := range []string{"the priority", "the weight", "the port"} {
			if _, err := uintField(ts[i].text, 16, w); err != nil {
				return err
			}
		}
		return targetField(ts[3].text, "the target")
	case "NAPTR":
		if err := need(6, `<order> <preference> "<flags>" "<service>" "<regexp>" <replacement>`); err != nil {
			return err
		}
		if err := plain(0, 1, 5); err != nil {
			return err
		}
		for i, w := range []string{"the order", "the preference"} {
			if _, err := uintField(ts[i].text, 16, w); err != nil {
				return err
			}
		}
		var cs [3]string
		for i := range cs {
			s, err := charString(ts[2+i])
			if err != nil {
				return err
			}
			if len(s) > 255 {
				return errors.New("NAPTR strings hold 255 bytes at most")
			}
			cs[i] = s
		}
		if !reNAPTRFlg.MatchString(cs[0]) {
			return fmt.Errorf("NAPTR flags %q are letters and digits only", cs[0])
		}
		if err := targetField(ts[5].text, "the replacement"); err != nil {
			return err
		}
		if cs[2] != "" && ts[5].text != "." {
			return errors.New(`a NAPTR record uses either a regexp or a replacement: with a regexp the replacement is "."`)
		}
	case "SOA":
		if err := need(7, "<mname> <rname> <serial> <refresh> <retry> <expire> <minimum>"); err != nil {
			return err
		}
		if err := plain(0, 1, 2, 3, 4, 5, 6); err != nil {
			return err
		}
		if err := nameField(ts[0].text, "the primary server (mname)"); err != nil {
			return err
		}
		if err := nameField(ts[1].text, "the mailbox (rname)"); err != nil {
			return err
		}
		for i, w := range []string{"the serial", "the refresh", "the retry", "the expire", "the minimum"} {
			if _, err := uintField(ts[2+i].text, 32, w); err != nil {
				return err
			}
		}
	case "CAA":
		if err := need(3, `<flags> <tag> "<value>"`); err != nil {
			return err
		}
		if err := plain(0, 1); err != nil {
			return err
		}
		if _, err := uintField(ts[0].text, 8, "the flags"); err != nil {
			return err
		}
		if !reCAATag.MatchString(ts[1].text) {
			return fmt.Errorf("CAA tag %q is 1 to 15 letters and digits (issue, issuewild, iodef, ...)", ts[1].text)
		}
		if _, err := charString(ts[2]); err != nil {
			return err
		}
	case "TLSA":
		if err := atLeast(4, "<usage> <selector> <matching type> <hex data>"); err != nil {
			return err
		}
		if err := plainAll(typ, ts); err != nil {
			return err
		}
		if n, err := uintField(ts[0].text, 8, "the usage"); err != nil {
			return err
		} else if n > 3 {
			return fmt.Errorf("TLSA usage %d is not 0 to 3", n)
		}
		if n, err := uintField(ts[1].text, 8, "the selector"); err != nil {
			return err
		} else if n > 1 {
			return fmt.Errorf("TLSA selector %d is not 0 or 1", n)
		}
		mt, err := uintField(ts[2].text, 8, "the matching type")
		if err != nil {
			return err
		}
		h, err := hexBlob(ts[3:])
		if err != nil {
			return err
		}
		if want := map[uint64]int{1: 32, 2: 64}[mt]; want != 0 && len(h) != want {
			return fmt.Errorf("a TLSA matching type %d digest is %d bytes, not %d", mt, want, len(h))
		}
	case "DS":
		if err := atLeast(4, "<key tag> <algorithm> <digest type> <hex digest>"); err != nil {
			return err
		}
		if err := plainAll(typ, ts); err != nil {
			return err
		}
		if _, err := uintField(ts[0].text, 16, "the key tag"); err != nil {
			return err
		}
		if _, err := uintField(ts[1].text, 8, "the algorithm"); err != nil {
			return err
		}
		dt, err := uintField(ts[2].text, 8, "the digest type")
		if err != nil {
			return err
		}
		h, err := hexBlob(ts[3:])
		if err != nil {
			return err
		}
		if want := map[uint64]int{1: 20, 2: 32, 4: 48}[dt]; want != 0 && len(h) != want {
			return fmt.Errorf("a DS digest type %d digest is %d bytes, not %d", dt, want, len(h))
		}
	case "DNSKEY":
		if err := atLeast(4, "<flags> <protocol> <algorithm> <base64 key>"); err != nil {
			return err
		}
		if err := plainAll(typ, ts); err != nil {
			return err
		}
		if _, err := uintField(ts[0].text, 16, "the flags"); err != nil {
			return err
		}
		if ts[1].text != "3" {
			return errors.New("the DNSKEY protocol is 3")
		}
		if _, err := uintField(ts[2].text, 8, "the algorithm"); err != nil {
			return err
		}
		var b strings.Builder
		for _, t := range ts[3:] {
			b.WriteString(t.text)
		}
		if k, err := base64.StdEncoding.DecodeString(b.String()); err != nil || len(k) == 0 {
			return errors.New("the DNSKEY key is not base64")
		}
	}
	return nil
}

func plainAll(typ string, ts []token) error {
	for i, t := range ts {
		if t.quoted {
			return fmt.Errorf("%s data field %d is written without quotes", typ, i+1)
		}
	}
	return nil
}

func hexBlob(ts []token) ([]byte, error) {
	var b strings.Builder
	for _, t := range ts {
		b.WriteString(t.text)
	}
	h, err := hex.DecodeString(b.String())
	if err != nil || len(h) == 0 {
		return nil, errors.New("the data is not hexadecimal (an even number of 0-9 and A-F)")
	}
	return h, nil
}

// normRData is the comparable form of rdata: tokens joined by one space,
// names and hex in one case, hex and base64 blobs joined, addresses in
// their canonical text. Unparsable data is returned as is.
func normRData(typ, data string) string {
	ts, err := tokenize(data)
	if err != nil {
		return data
	}
	f := make([]string, len(ts))
	for i, t := range ts {
		f[i] = t.text
	}
	lower := func(idx ...int) {
		for _, i := range idx {
			if i < len(f) {
				f[i] = strings.ToLower(f[i])
			}
		}
	}
	blob := func(from int, upper bool) {
		if len(f) > from {
			s := strings.Join(f[from:], "")
			if upper {
				s = strings.ToUpper(s)
			}
			f = append(f[:from], s)
		}
	}
	switch typ {
	case "A", "AAAA":
		if a, err := netip.ParseAddr(f[0]); err == nil && len(f) == 1 {
			f[0] = a.String()
		}
	case "CNAME", "PTR", "NS":
		lower(0)
	case "MX":
		lower(1)
	case "SRV":
		lower(3)
	case "NAPTR":
		lower(5)
	case "SOA":
		lower(0, 1)
	case "TLSA", "DS":
		blob(3, true)
	case "DNSKEY":
		blob(3, false)
	}
	return strings.Join(f, " ")
}

// rdataTarget is the name a record points at (NS, CNAME, MX, SRV), or "".
func rdataTarget(typ, data string) string {
	ts, err := tokenize(data)
	if err != nil {
		return ""
	}
	idx := map[string]int{"NS": 0, "CNAME": 0, "MX": 1, "SRV": 3}
	i, ok := idx[typ]
	if !ok || i >= len(ts) {
		return ""
	}
	return strings.ToLower(ts[i].text)
}
