package ui

import (
	"strings"
)

// Account tab: Xbox sign-in state, device code, profile and token info.

// row renders a "label  value" line for the info panels.
func row(label, value string) string {
	return styleLabel.Render(label) + value + "\n"
}

func (m *Model) renderAccount(w, h int) string {
	var b strings.Builder
	b.WriteString(styleBold.Render("Xbox account") + "\n\n")

	switch {
	case m.loggingIn:
		if m.deviceCode.UserCode == "" {
			b.WriteString(styleDim.Render("Requesting a device code from Microsoft…") + "\n")
			break
		}
		b.WriteString(styleDim.Render("Open this link in a browser:") + "\n")
		b.WriteString(styleAccentB.Render("  "+m.deviceCode.VerificationURI) + "\n\n")
		b.WriteString(styleDim.Render("Enter this code:") + "\n")
		b.WriteString("  " + styleCode.Render(" "+m.deviceCode.UserCode+" ") + "\n\n")
		b.WriteString(styleDim.Render("Waiting for you to finish signing in…") + "\n")
		b.WriteString(styleFaint.Render("o open link · c copy code · esc cancel") + "\n")

	case !m.signedIn:
		b.WriteString(styleDim.Render("Not signed in.") + "\n\n")
		b.WriteString(styleText.Render("Press Enter to sign in with your Microsoft / Xbox account.") + "\n")
		b.WriteString(styleFaint.Render("You will get a link and a short code. The token is stored locally in:") + "\n")
		b.WriteString(styleFaint.Render("  "+m.auth.TokenPath()) + "\n")
		b.WriteString(styleFaint.Render("The upstream server sees this Xbox account as the player.") + "\n")

	default:
		b.WriteString(row("Status", styleGreenB.Render("● Signed in")))
		gt := m.profile.Gamertag
		if gt == "" {
			gt = "—"
		}
		b.WriteString(row("Gamertag", styleBold.Render(gt)))
		b.WriteString(row("XUID", styleText.Render(orDash(m.profile.XUID))))
		b.WriteString(row("UUID", styleText.Render(orDash(m.profile.UUID))))
		if tok := m.auth.Token(); tok != nil && !tok.Expiry.IsZero() {
			b.WriteString(row("Access token", styleText.Render("expires "+tok.Expiry.Local().Format("2006-01-02 15:04:05"))))
			if tok.RefreshToken != "" {
				b.WriteString(row("Refresh token", styleGreen.Render("cached (auto-refresh)")))
			}
		}
		b.WriteString(row("Token file", styleFaint.Render(m.auth.TokenPath())))
		b.WriteString("\n")
		b.WriteString(styleFaint.Render("Enter refresh profile · /logout sign out · /login switch account") + "\n")
	}
	return panel(b.String(), w, h)
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
