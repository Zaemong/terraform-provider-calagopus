package provider

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// The tables below follow PUT /api/admin/settings in panel 1.2.11
// (backend/src/routes/api/admin/settings.rs). Lengths and ranges are the
// panel's garde rules, and the defaults in the descriptions come from
// shared/src/settings/*.rs.

func atLeast(n int64) []validator.Int64 { return []validator.Int64{int64validator.AtLeast(n)} }

func between(lo, hi int64) []validator.Int64 {
	return []validator.Int64{int64validator.Between(lo, hi)}
}

func length(lo, hi int) []validator.String {
	return []validator.String{stringvalidator.LengthBetween(lo, hi)}
}

func oneOf(values ...string) []validator.String {
	return []validator.String{stringvalidator.OneOf(values...)}
}

var (
	hexColorRegexp     = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	pwaCategoryRegexp  = regexp.MustCompile(`^[a-z0-9-]+$`)
	noTrailingSlashURL = regexp.MustCompile(`^https?://[^\s]*[^/\s]$`)
)

func hexColor() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(hexColorRegexp, "must be a color such as #6c5ce7")}
}

// panelURL is an http(s) URL without a trailing slash. The panel strips the slash
// when it saves the URL, which would show as a change on every plan.
func panelURL() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(noTrailingSlashURL,
		"must be an http:// or https:// URL without a trailing slash")}
}

func str(name, desc string, v ...validator.String) settingField {
	return settingField{name: name, kind: kindString, desc: desc, str: v}
}

func nullableStr(name, desc string, v ...validator.String) settingField {
	return settingField{name: name, kind: kindString, desc: desc + ` Set to "" to clear it.`, nullable: true, str: v}
}

func integer(name, desc string, v ...validator.Int64) settingField {
	return settingField{name: name, kind: kindInt, desc: desc, i64: v}
}

func boolean(name, desc string) settingField {
	return settingField{name: name, kind: kindBool, desc: desc}
}

func count(name, what string, def int) settingField {
	return integer(name, fmt.Sprintf("Maximum %s. Panel default: %d.", what, def), int64validator.AtLeast(0))
}

func writeOnly(name, json, desc string, v ...validator.String) settingField {
	return settingField{name: name, json: json, kind: kindString, writeOnly: true,
		desc: desc + " Write-only: it is sent to the panel and not stored in state. " +
			"Change secret_version to send a new value.", str: v}
}

var secretVersion = settingField{
	name: "secret_version", kind: kindInt, localOnly: true,
	desc: "Any number. Change it to send the write-only values again, such as after rotating a secret. " +
		"Terraform cannot see changes to write-only values, and the panel does not return them.",
}

// rateLimitKeys are the rate limits of PayloadRatelimits.
var rateLimitKeys = []string{
	"auth_register", "auth_login", "auth_login_checkpoint", "auth_login_checkpoint_email",
	"auth_login_security_key", "auth_password_forgot", "auth_password_reset", "auth_email_verification",
	"client", "client_account_email_resend_verification", "client_servers_backups_create",
	"client_servers_files_pull", "client_servers_files_pull_query", "client_servers_subusers_create",
	"remote", "remote_sftp_auth", "remote_enroll",
}

// apiKeySettings is calagopus_settings: the settings an API key with
// settings.read and settings.update can change.
var apiKeySettings = settingsTable{
	{
		name: "app",
		desc: "General panel settings. The panel URL, two-factor and password login are in calagopus_session_settings.",
		fields: []settingField{
			str("name", `Panel name, 1 to 64 characters. Panel default: "Calagopus".`, length(1, 64)...),
			str("icon", `Icon URL or path, 1 to 255 characters. Panel default: "/icon.svg".`, length(1, 255)...),
			nullableStr("icon_light", "Icon for the light theme, 1 to 255 characters.", length(0, 255)...),
			nullableStr("banner", "Banner image, 1 to 255 characters.", length(0, 255)...),
			nullableStr("banner_light", "Banner for the light theme, 1 to 255 characters.", length(0, 255)...),
			str("language", `Default language code, such as "en". Panel default: "en".`, length(2, 15)...),
			boolean("email_verification_required", "Whether users must verify their email address. "+
				"Needs a mail transport (calagopus_session_settings mail). Panel default: false."),
			str("session_cookie", `Name of the session cookie. Panel default: "calagopus_session".`, length(1, 255)...),
			integer("session_duration_seconds", "Session lifetime, 60 to 31536000 seconds. Panel default: 604800 (7 days).",
				int64validator.Between(60, 31536000)),
			boolean("telemetry_enabled", "Whether the panel sends telemetry. Panel default: true."),
			boolean("registration_enabled", "Whether visitors can register accounts. Panel default: true."),
		},
	},
	{
		name: "metadata",
		desc: "Page metadata and the progressive web app (PWA). PWA icons, screenshots and shortcuts are not managed.",
		fields: []settingField{
			nullableStr("description", "Page description, 1 to 320 characters.", length(0, 320)...),
			str("theme_color", `Theme color such as "#6c5ce7". Panel default: "#6c5ce7".`, hexColor()...),
			nullableStr("og_image", "Open Graph image, 1 to 255 characters.", length(0, 255)...),
			str("twitter_card", `"summary" or "summary_large_image".`, oneOf("summary", "summary_large_image")...),
			boolean("indexable", "Whether search engines may index the panel. Panel default: true."),
			boolean("pwa_enabled", "Whether the panel is installable as a PWA. Panel default: true."),
			nullableStr("pwa_name", "PWA name, 1 to 64 characters. Defaults to the panel name.", length(0, 64)...),
			nullableStr("pwa_short_name", "PWA short name, 1 to 32 characters. Defaults to the panel name.", length(0, 32)...),
			str("pwa_display", `"fullscreen", "standalone", "minimal_ui" or "browser".`,
				oneOf("fullscreen", "standalone", "minimal_ui", "browser")...),
			str("pwa_background_color", `PWA background color. Panel default: "#222222".`, hexColor()...),
			{name: "pwa_categories", kind: kindStringList,
				desc: "Up to 10 PWA categories of lower-case letters, digits and hyphens, 1 to 32 characters each.",
				list: []validator.List{listvalidator.SizeAtMost(10), listvalidator.ValueStringsAre(
					stringvalidator.LengthBetween(1, 32),
					stringvalidator.RegexMatches(pwaCategoryRegexp, "must use a-z, 0-9 and -"))}},
		},
	},
	{
		name: "webauthn",
		desc: "Security keys (WebAuthn). The relying party ID and origin are in calagopus_session_settings.",
		fields: []settingField{
			boolean("enabled", "Whether users can use security keys. Panel default: true."),
			boolean("allow_discoverable", "Whether discoverable credentials (passkeys) are allowed. Panel default: true."),
			integer("authentication_timeout_seconds", "30 to 600 seconds. Panel default: 300.", int64validator.Between(30, 600)),
			integer("registration_timeout_seconds", "30 to 600 seconds. Panel default: 300.", int64validator.Between(30, 600)),
		},
	},
	{
		name: "server",
		desc: "Limits and options for servers.",
		fields: []settingField{
			integer("max_file_manager_view_size", "Largest file the file manager opens, in bytes. Panel default: 10485760.",
				int64validator.AtLeast(0)),
			integer("max_file_manager_content_search_size", "Largest file searched by content, in bytes. Panel default: 5242880.",
				int64validator.AtLeast(0)),
			count("max_file_manager_search_results", "file manager search results", 100),
			count("max_subuser_count", "subusers per server", 25),
			count("max_schedule_step_count", "steps per schedule", 50),
			count("max_backup_group_count", "backup groups per server", 10),
			count("max_firewall_rule_count", "firewall rules per server", 100),
			count("max_firewall_rule_source_count", "sources per firewall rule", 50),
			count("max_tunnel_connection_count", "tunnel connections per server", 25),
			count("max_tunnel_port_count", "tunnel ports per server", 10),
			count("max_database_instance_database_count", "databases per database instance", 10),
			count("max_database_instance_user_count", "users per database instance", 10),
			boolean("allow_overwriting_custom_docker_image", "Panel default: true."),
			boolean("allow_viewing_installation_logs", "Panel default: true."),
			boolean("allow_acknowledging_installation_failure", "Panel default: true."),
			boolean("allow_viewing_transfer_progress", "Panel default: true."),
			{name: "trash", kind: kindObject, desc: "Default trash policy of servers. 0 turns a limit off.",
				sub: []settingField{
					{name: "retention_seconds", json: "retention", kind: kindInt, required: true,
						desc: "How long deleted files are kept, 0 to 31536000 seconds. Panel default: 604800.",
						i64:  between(0, 31536000)},
					{name: "usage_threshold", kind: kindInt, required: true,
						desc: "Disk usage in percent of the limit at which the trash is emptied, 0 to 100. Panel default: 90.",
						i64:  between(0, 100)},
				}},
			boolean("allow_changing_trash_settings", "Whether users can change the trash policy of their servers. Panel default: true."),
			str("container_prelude", `Prompt shown in the server console. Panel default: "container@calagopus~".`, length(1, 255)...),
		},
	},
	{
		name: "user",
		desc: "Limits and options for users. The order of the menu is not managed.",
		fields: []settingField{
			count("max_server_group_count", "server groups per user", 25),
			count("max_api_key_count", "API keys per user", 50),
			count("max_command_snippet_count", "command snippets per user", 100),
			count("max_security_key_count", "security keys per user", 50),
			count("max_ssh_key_count", "SSH keys per user", 50),
			count("max_settings_count", "stored user settings per user", 512),
			integer("max_settings_value_bytes", "Largest stored user setting, in bytes. Panel default: 16384.",
				int64validator.AtLeast(0)),
			boolean("allow_changing_language", "Panel default: true."),
			boolean("allow_changing_avatar", "Panel default: true."),
		},
	},
	{
		name: "activity",
		desc: "How long activity logs are kept.",
		fields: []settingField{
			integer("admin_log_retention_days", "1 to 3650 days. Panel default: 180.", int64validator.Between(1, 3650)),
			{name: "admin_log_retention_count", kind: kindInt, nullable: true,
				desc: "Most admin log entries kept. Set to 0 for no limit (the panel default).", i64: atLeast(0)},
			integer("user_log_retention_days", "1 to 3650 days. Panel default: 180.", int64validator.Between(1, 3650)),
			{name: "user_log_retention_count", kind: kindInt, nullable: true,
				desc: "Most user log entries kept. Set to 0 for no limit (the panel default).", i64: atLeast(0)},
			integer("server_log_retention_days", "1 to 3650 days. Panel default: 90.", int64validator.Between(1, 3650)),
			{name: "server_log_retention_count", kind: kindInt, nullable: true,
				desc: "Most server log entries kept. Set to 0 for no limit (the panel default).", i64: atLeast(0)},
			boolean("server_log_admin_activity", "Whether admin actions show in server activity. Panel default: true."),
			boolean("server_log_schedule_activity", "Whether schedule runs show in server activity. Panel default: true."),
			str("server_hide_activity_ips", `Whose IP addresses are hidden in server activity: "admins", "all_users" or "none". Panel default: "none".`,
				oneOf("admins", "all_users", "none")...),
		},
	},
	{
		name: "ratelimits",
		desc: "Rate limits. Only the limits in the limits map are managed.",
		fields: []settingField{
			{name: "limits", kind: kindLimitMap, limitKey: rateLimitKeys,
				desc: "Rate limits by name, such as client or auth_login. Each limit is replaced as a whole."},
			{name: "exempt_ips", kind: kindStringSet, sameItem: sameCIDR,
				desc: "Up to 256 IP addresses or networks that are not rate limited. " +
					"An address without a prefix length is the same as /32 (or /128).",
				set: []validator.Set{setvalidator.SizeAtMost(256)}},
			{name: "exempt_api_keys", kind: kindStringSet, sameItem: sameUUID,
				desc: "Up to 256 API key UUIDs that are not rate limited. The keys must exist.",
				set:  []validator.Set{setvalidator.SizeAtMost(256), setvalidator.ValueStringsAre(uuidValidator())}},
		},
	},
	captchaGroup,
	{
		name: "updates",
		desc: "Tokens the panel uses to check for Wings and database agent releases.",
		fields: []settingField{
			nullableWriteOnly("wings_release_token_wo", "wings_release_token",
				"Token for Wings releases, 1 to 1024 characters."),
			nullableWriteOnly("db_agent_release_token_wo", "db_agent_release_token",
				"Token for database agent releases, 1 to 1024 characters."),
			secretVersion,
		},
	},
}

func nullableWriteOnly(name, json, desc string) settingField {
	f := writeOnly(name, json, desc+` Set to "" to clear it.`, length(0, 1024)...)
	f.nullable = true
	return f
}

func sameUUID(a, b string) bool { return strings.EqualFold(a, b) }

var captchaGroup = settingGroup{
	name: "captcha",
	json: "captcha_provider",
	desc: "Captcha on login and registration. The whole block is sent on every update. " +
		"A captcha also blocks the session login of calagopus_session_settings.",
	fields: []settingField{
		{name: "type", kind: kindString, required: true,
			desc: `"none", "turnstile", "recaptcha", "hcaptcha", "friendly_captcha" or "cap".`,
			str:  oneOf("none", "turnstile", "recaptcha", "hcaptcha", "friendly_captcha", "cap")},
		str("site_key", "Site key, 1 to 255 characters.", length(1, 255)...),
		writeOnly("secret_key_wo", "secret_key", "Secret key (the API key for friendly_captcha), 1 to 255 characters.",
			length(1, 255)...),
		boolean("v3", "For recaptcha: whether it is reCAPTCHA v3."),
		{name: "threshold", kind: kindFloat, desc: "For recaptcha v3: the lowest accepted score, 0 to 1. Panel default: 0.5.",
			f64: []validator.Float64{float64validator.Between(0, 1)}},
		str("api_url", "For cap: the URL of the Cap server.", length(1, 255)...),
		secretVersion,
	},
	variants: map[string]variant{
		"none":             {},
		"turnstile":        {required: []string{"site_key", "secret_key_wo"}},
		"hcaptcha":         {required: []string{"site_key", "secret_key_wo"}},
		"friendly_captcha": {required: []string{"site_key", "secret_key_wo"}},
		"recaptcha":        {required: []string{"site_key", "secret_key_wo", "v3"}, optional: []string{"threshold"}},
		"cap":              {required: []string{"api_url", "site_key", "secret_key_wo"}},
	},
	adjust: func(m map[string]any) {
		// Friendly Captcha calls its secret api_key (shared/src/settings/mod.rs).
		if m["type"] == "friendly_captcha" {
			if v, ok := m["secret_key"]; ok {
				m["api_key"] = v
				delete(m, "secret_key")
			}
		}
	},
}

// sessionSettings is calagopus_session_settings: the settings the panel only
// lets an administrator change with a session (identity_settings in
// backend/src/routes/api/admin/settings.rs).
var sessionSettings = settingsTable{
	{
		name: "app",
		desc: "Panel URLs, two-factor and password login.",
		fields: []settingField{
			str("url", "Primary URL of the panel, without a trailing slash. Used in links and emails.", panelURL()...),
			{name: "additional_urls", kind: kindStringSet,
				desc: "Up to 32 more URLs the panel is reached at, without trailing slashes. Do not repeat url.",
				set:  []validator.Set{setvalidator.SizeAtMost(32), setvalidator.ValueStringsAre(panelURL()...)}},
			str("two_factor_requirement", `Who must use two-factor authentication: "admins", "all_users" or "none". Panel default: "none".`,
				oneOf("admins", "all_users", "none")...),
			{name: "two_factor_accepted_methods", kind: kindStringSet,
				desc: `Methods that satisfy the requirement: "totp", "security_key" and "email". ` +
					`Panel default: ["totp", "security_key"]. Must not be empty while two-factor is required.`,
				set: []validator.Set{setvalidator.ValueStringsAre(stringvalidator.OneOf("totp", "security_key", "email"))}},
			boolean("email_two_factor_enabled", "Whether codes can be sent by email. Needs a mail transport. Panel default: false."),
			boolean("password_login_enabled", "Whether users can log in with a password. "+
				"Turning it off needs an enabled OAuth provider. It also stops the session login of this provider. Panel default: true."),
		},
	},
	{
		name: "webauthn",
		desc: "WebAuthn relying party.",
		fields: []settingField{
			str("rp_id", `Relying party ID, usually the panel's host name. Panel default: "localhost".`, length(1, 255)...),
			str("rp_origin", `Relying party origin, such as "https://panel.example.com". Panel default: "http://localhost".`, length(1, 255)...),
		},
	},
	{
		name: "mail",
		json: "mail_mode",
		desc: "How the panel sends email. The whole block is sent on every update, so optional fields left out are cleared.",
		fields: []settingField{
			{name: "type", kind: kindString, required: true, desc: `"none", "smtp", "sendmail" or "filesystem".`,
				str: oneOf("none", "smtp", "sendmail", "filesystem")},
			str("host", "For smtp: the server's host name.", length(1, 255)...),
			integer("port", "For smtp: the server's port.", int64validator.Between(1, 65535)),
			writeOnly("username_wo", "username", "For smtp: the user name, 1 to 255 characters.", length(1, 255)...),
			writeOnly("password_wo", "password", "For smtp: the password, 1 to 255 characters.", length(1, 255)...),
			str("tls_mode", `For smtp: "none", "start_tls" or "implicit_tls".`, oneOf("none", "start_tls", "implicit_tls")...),
			boolean("skip_cert_validation", "For smtp: whether to accept any TLS certificate. Panel default: false."),
			str("helo_domain", "For smtp: the name sent in HELO.", length(1, 255)...),
			str("command", "For sendmail: the command to run.", length(1, 255)...),
			str("path", "For filesystem: the directory the mail is written to.", length(1, 255)...),
			str("from_address", "Sender address.", length(1, 255)...),
			str("from_name", "Sender name.", length(1, 255)...),
			secretVersion,
		},
		variants: map[string]variant{
			"none": {},
			"smtp": {required: []string{"host", "port", "tls_mode", "from_address"},
				optional: []string{"username_wo", "password_wo", "skip_cert_validation", "helo_domain", "from_name"}},
			"sendmail":   {required: []string{"command", "from_address"}, optional: []string{"from_name"}},
			"filesystem": {required: []string{"path", "from_address"}, optional: []string{"from_name"}},
		},
	},
	{
		name: "storage",
		json: "storage_driver",
		desc: "Where the panel stores uploads such as avatars. The whole block is sent on every update.",
		fields: []settingField{
			{name: "type", kind: kindString, required: true, desc: `"filesystem" or "s3".`, str: oneOf("filesystem", "s3")},
			str("path", "For filesystem: the directory.", length(1, 255)...),
			str("public_url", "For s3: the public URL of the bucket.", length(1, 255)...),
			writeOnly("access_key_wo", "access_key", "For s3: the access key, 1 to 512 characters.", length(1, 512)...),
			writeOnly("secret_key_wo", "secret_key", "For s3: the secret key, 1 to 512 characters.", length(1, 512)...),
			str("bucket", "For s3: the bucket, 1 to 63 characters.", length(1, 63)...),
			str("region", "For s3: the region, 1 to 63 characters.", length(1, 63)...),
			str("endpoint", "For s3: the endpoint.", length(1, 255)...),
			boolean("path_style", "For s3: whether to use path-style URLs."),
			secretVersion,
		},
		variants: map[string]variant{
			"filesystem": {required: []string{"path"}},
			"s3": {required: []string{"public_url", "access_key_wo", "secret_key_wo", "bucket", "region", "endpoint",
				"path_style"}},
		},
	},
}
