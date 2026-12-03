// Package ldapauth wraps the subset of LDAP/AD operations WeKnora needs for
// directory-backed login: connect (plain / StartTLS / LDAPS), bind as the
// configured service account, search for a user entry, and re-bind as that
// entry to verify a password.
//
// The package is deliberately transport-only: it knows nothing about WeKnora
// accounts, tenants or provisioning. Everything above it lives in
// application/service/platform_auth_provider.go.
package ldapauth

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// DefaultTimeout bounds every directory call when the configuration does not
// specify one. A hanging directory must never hold an HTTP login request open.
const DefaultTimeout = 8 * time.Second

// Config is the resolved, transport-level directory configuration.
type Config struct {
	Host            string
	Port            int
	UseTLS          bool
	StartTLS        bool
	SkipTLSVerify   bool
	BindDN          string
	BindPassword    string
	BaseDN          string
	UserSearchBase  string
	UserFilter      string
	UserNameAttr    string
	UserEmailAttr   string
	UserDisplayAttr string
	// UserGroupAttr is the multi-valued attribute listing the user's groups.
	// Blank falls back to DefaultGroupAttr.
	UserGroupAttr string
	Timeout       time.Duration
}

// DefaultGroupAttr is the group-membership attribute used when none is configured.
const DefaultGroupAttr = "memberOf"

func (c Config) groupAttr() string {
	if v := strings.TrimSpace(c.UserGroupAttr); v != "" {
		return v
	}
	return DefaultGroupAttr
}

func (c Config) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return DefaultTimeout
}

// searchBase returns the subtree the user search starts from.
func (c Config) searchBase() string {
	if strings.TrimSpace(c.UserSearchBase) != "" {
		return strings.TrimSpace(c.UserSearchBase)
	}
	return strings.TrimSpace(c.BaseDN)
}

// filterTemplate returns the configured user filter, or a mail-based default.
func (c Config) filterTemplate() string {
	if strings.TrimSpace(c.UserFilter) != "" {
		return strings.TrimSpace(c.UserFilter)
	}
	return "(mail=%s)"
}

// Entry is a matched directory entry with all mapped attributes pre-resolved.
type Entry struct {
	DN         string
	Username   string
	Email      string
	Display    string
	Subject    string
	Attributes map[string]string
	// Groups holds the raw values of the group attribute (DNs or plain names),
	// trimmed and deduplicated in directory order. Use GroupMatches /
	// ExtractGroupCN to compare them with configured group names.
	Groups []string
}

var (
	// ErrNoUserMatch is returned when the search filter matches no entry.
	ErrNoUserMatch = errors.New("no matching directory entry")
	// ErrInvalidCredentials is returned when the user bind is rejected.
	ErrInvalidCredentials = errors.New("directory rejected the credentials")
	// ErrConfigIncomplete is returned when the host/base DN is missing.
	ErrConfigIncomplete = errors.New("ldap host and base dn are required")
)

// dial opens a connection and leaves it unbound.
func dial(cfg Config) (*ldap.Conn, error) {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return nil, ErrConfigIncomplete
	}
	port := cfg.Port
	if port <= 0 {
		if cfg.UseTLS {
			port = 636
		} else {
			port = 389
		}
	}
	address := net.JoinHostPort(host, strconv.Itoa(port))

	scheme := "ldap"
	if cfg.UseTLS {
		scheme = "ldaps"
	}
	rawURL := scheme + "://" + address

	var opts []ldap.DialOpt
	if cfg.UseTLS {
		opts = append(opts, ldap.DialWithTLSConfig(&tls.Config{
			ServerName:         host,
			InsecureSkipVerify: cfg.SkipTLSVerify,
			MinVersion:         tls.VersionTLS12,
		}))
	}

	conn, err := ldap.DialURL(rawURL, opts...)
	if err != nil {
		return nil, fmt.Errorf("ldap dial %s failed: %w", address, err)
	}
	conn.SetTimeout(cfg.timeout())

	if !cfg.UseTLS && cfg.StartTLS {
		if err := conn.StartTLS(&tls.Config{
			ServerName:         host,
			InsecureSkipVerify: cfg.SkipTLSVerify,
			MinVersion:         tls.VersionTLS12,
		}); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("ldap starttls failed: %w", err)
		}
	}
	return conn, nil
}

// ServiceBind opens a connection and binds with the configured service
// account. An empty BindDN performs an anonymous bind, which is what many
// read-only directories expect.
func ServiceBind(cfg Config) (*ldap.Conn, error) {
	conn, err := dial(cfg)
	if err != nil {
		return nil, err
	}
	if err := conn.Bind(cfg.BindDN, cfg.BindPassword); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ldap service bind failed: %w", err)
	}
	return conn, nil
}

// SearchUser finds the single entry matching `identifier` through the
// configured filter. `%s` in the filter is replaced with the LDAP-escaped
// identifier; a filter without `%s` is used verbatim (useful for
// group-scoped filters combined by the operator).
func SearchUser(conn *ldap.Conn, cfg Config, identifier string) (*Entry, error) {
	base := cfg.searchBase()
	if base == "" {
		return nil, ErrConfigIncomplete
	}

	escaped := ldap.EscapeFilter(identifier)
	template := cfg.filterTemplate()
	var filter string
	if strings.Contains(template, "%s") {
		filter = strings.ReplaceAll(template, "%s", escaped)
	} else {
		filter = template
	}

	attrs := []string{"*"}
	groupAttr := cfg.groupAttr()
	for _, a := range []string{cfg.UserNameAttr, cfg.UserEmailAttr, cfg.UserDisplayAttr, groupAttr, "entryUUID", "objectGUID", "uid"} {
		if a = strings.TrimSpace(a); a != "" {
			attrs = append(attrs, a)
		}
	}

	req := ldap.NewSearchRequest(
		base,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		2, // size limit: we only ever want one entry
		0,
		false,
		filter,
		attrs,
		nil,
	)

	res, err := conn.Search(req)
	if err != nil {
		// A size-limit breach is reported as an error but still carries the
		// entries; treat it as "found, but ambiguous".
		if !strings.Contains(strings.ToLower(err.Error()), "size limit") {
			return nil, err
		}
	}
	if res == nil || len(res.Entries) == 0 {
		return nil, ErrNoUserMatch
	}
	if len(res.Entries) > 1 {
		return nil, fmt.Errorf("filter matched %d entries, expected exactly one", len(res.Entries))
	}

	e := res.Entries[0]
	entry := &Entry{DN: e.DN, Attributes: map[string]string{}}

	read := func(attr string) string {
		attr = strings.TrimSpace(attr)
		if attr == "" {
			return ""
		}
		v := strings.TrimSpace(e.GetAttributeValue(attr))
		if v != "" {
			entry.Attributes[attr] = v
		}
		return v
	}

	entry.Username = read(cfg.UserNameAttr)
	entry.Email = read(cfg.UserEmailAttr)
	entry.Display = read(cfg.UserDisplayAttr)
	entry.Subject = detectSubject(e, entry)
	entry.Groups = normalizeGroupValues(e.GetAttributeValues(groupAttr))

	// Aliases operators commonly expect to see in the test panel even when
	// they are not the mapped attribute.
	for _, a := range []string{"cn", "displayName", "mail", "sAMAccountName", "uid"} {
		if _, ok := entry.Attributes[a]; !ok {
			if v := strings.TrimSpace(e.GetAttributeValue(a)); v != "" {
				entry.Attributes[a] = v
			}
		}
	}
	return entry, nil
}

// normalizeGroupValues trims values, drops empties and removes duplicates
// (exact match) while preserving directory order. Returns nil when empty.
func normalizeGroupValues(values []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// parseGroupDN parses group as a DN and returns its first RDN's first
// attribute value. ok is false when group is not a well-formed DN.
func parseGroupDN(group string) (value string, ok bool) {
	group = strings.TrimSpace(group)
	if group == "" || !strings.Contains(group, "=") {
		return "", false
	}
	dn, err := ldap.ParseDN(group)
	if err != nil || dn == nil || len(dn.RDNs) == 0 || len(dn.RDNs[0].Attributes) == 0 {
		return "", false
	}
	return strings.TrimSpace(dn.RDNs[0].Attributes[0].Value), true
}

// ExtractGroupCN returns the unescaped value of the first RDN when group is a
// DN (e.g. "CN=研发部,OU=Groups,DC=example,DC=com" → "研发部"). Anything that
// is not a DN is returned trimmed and otherwise unchanged.
func ExtractGroupCN(group string) string {
	if v, ok := parseGroupDN(group); ok && v != "" {
		return v
	}
	return strings.TrimSpace(group)
}

// GroupMatches reports whether a directory group value (usually a DN, or a
// plain name) satisfies a configured mapping group, case-insensitively.
// A mapping written as a full DN must equal the directory value (DNs are
// compared case-insensitively on type and value); a mapping written as
// a bare name matches the directory value itself or its extracted CN.
func GroupMatches(userGroup, mappingGroup string) bool {
	userGroup = strings.TrimSpace(userGroup)
	mappingGroup = strings.TrimSpace(mappingGroup)
	if userGroup == "" || mappingGroup == "" {
		return false
	}
	if strings.EqualFold(userGroup, mappingGroup) {
		return true
	}
	if _, mappingIsDN := parseGroupDN(mappingGroup); mappingIsDN {
		return canonicalDN(userGroup) == canonicalDN(mappingGroup)
	}
	return strings.EqualFold(ExtractGroupCN(userGroup), mappingGroup)
}

// canonicalDN lower-cases the types and values of a parsed DN so "CN=a,OU=b"
// and "cn=a,ou=b" compare equal. Non-DNs are just trimmed and lower-cased.
func canonicalDN(v string) string {
	dn, err := ldap.ParseDN(strings.TrimSpace(v))
	if err != nil || dn == nil {
		return strings.ToLower(strings.TrimSpace(v))
	}
	rdns := make([]string, 0, len(dn.RDNs))
	for _, rdn := range dn.RDNs {
		attrs := make([]string, 0, len(rdn.Attributes))
		for _, a := range rdn.Attributes {
			attrs = append(attrs, strings.ToLower(strings.TrimSpace(a.Type))+"="+strings.ToLower(strings.TrimSpace(a.Value)))
		}
		rdns = append(rdns, strings.Join(attrs, "+"))
	}
	return strings.Join(rdns, ",")
}

// detectSubject picks the most stable identifier the directory exposes,
// preferring entryUUID (OpenLDAP / 389DS) then objectGUID (Active Directory).
// Falls back to the DN, which is stable in practice for a given entry.
func detectSubject(e *ldap.Entry, entry *Entry) string {
	if v := strings.TrimSpace(e.GetAttributeValue("entryUUID")); v != "" {
		entry.Attributes["entryUUID"] = v
		return v
	}
	if raw := e.GetRawAttributeValue("objectGUID"); len(raw) == 16 {
		guid := formatObjectGUID(raw)
		entry.Attributes["objectGUID"] = guid
		return guid
	}
	return e.DN
}

// formatObjectGUID renders an AD objectGUID (a 16-byte little-endian binary)
// in the canonical 8-4-4-4-12 textual form.
func formatObjectGUID(b []byte) string {
	if len(b) != 16 {
		return ""
	}
	return fmt.Sprintf(
		"%02x%02x%02x%02x-%02x%02x-%02x%02x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		b[3], b[2], b[1], b[0],
		b[5], b[4],
		b[7], b[6],
		b[8], b[9],
		b[10], b[11], b[12], b[13], b[14], b[15],
	)
}

// VerifyPassword opens a fresh connection and binds as the given DN. Using a
// separate connection (rather than rebinding the service connection) keeps the
// service session intact for any follow-up reads and avoids a partially
// authenticated connection being reused.
func VerifyPassword(cfg Config, dn, password string) error {
	if strings.TrimSpace(password) == "" {
		return ErrInvalidCredentials
	}
	conn, err := dial(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	if err := conn.Bind(dn, password); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return ErrInvalidCredentials
		}
		return fmt.Errorf("ldap user bind failed: %w", err)
	}
	return nil
}

// DetectSubjectAttribute reports whether the directory exposes entryUUID or
// objectGUID on a sample entry, so the test panel can tell operators which
// attribute carries the stable subject id in this deployment.
func DetectSubjectAttribute(conn *ldap.Conn, cfg Config) (string, error) {
	base := cfg.searchBase()
	if base == "" {
		return "", ErrConfigIncomplete
	}
	req := ldap.NewSearchRequest(
		base,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		1, 0, false,
		"(objectClass=*)",
		[]string{"entryUUID", "objectGUID"},
		nil,
	)
	res, err := conn.Search(req)
	if err != nil || res == nil || len(res.Entries) == 0 {
		return "", err
	}
	if v := strings.TrimSpace(res.Entries[0].GetAttributeValue("entryUUID")); v != "" {
		return "entryUUID", nil
	}
	if raw := res.Entries[0].GetRawAttributeValue("objectGUID"); len(raw) == 16 {
		return "objectGUID", nil
	}
	return "", nil
}
