# Security policy

## Reporting a vulnerability

Please report vulnerabilities privately, not in a public issue. On GitHub, open the repository's
**Security** tab and choose **Report a vulnerability** (private vulnerability reporting). Describe the
problem, how to reproduce it and what an attacker could do with it. You will get an answer as soon as
possible; please wait for a fix before you disclose it. If that button is missing, open an issue
that only asks for a private contact, with no details of the problem.

## Scope and known design choices

- **The override page has no authentication, by design.** Anyone who can reach
  `http://<backend-vm-ip>:8080` can snooze or resume the shutdown. Keep the backend LAN-only and never
  forward its port to the internet. Posts from another site (a different `Origin`) are refused. Reports
  that only restate "the LAN page has no login" are out of scope; ways around the `Origin` check, or
  ways to reach the page from outside the LAN, are in scope.
- **The heartbeat endpoint is unauthenticated too.** A device on your LAN can fake heartbeats and
  so keep the servers from shutting down during an outage. Treat your LAN as trusted.
- **NUT password.** The servers' NUT clients log in to the backend's NUT server with `NUT_USER` and
  `NUT_PASSWORD`. Choose a strong password; NUT sends it in clear text over the LAN.
- **SES credentials** (`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`) stay in `deploy/.env`, which is
  gitignored. Never commit it. Give the IAM user only `ses:SendEmail` (see the README).
