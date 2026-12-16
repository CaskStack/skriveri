# Skriveri security policy

## Report privately

Email the maintainer using the address on [CaskStack’s contact page](https://caskstack.com/contact). Use the subject **Skriveri security report**. Keep details out of public issues, pull requests and discussions.

Include the affected version or commit, Go and Laravel Go versions, storage driver, affected feature, expected behavior and observed impact. Use a disposable site and fictional data for any reproduction. Leave out credentials, private URLs, submissions, backups and production logs. Ask for a secure exchange before sending sensitive material.

## Supported versions and ownership

The CaskStack maintainer owns triage, patch review, release and disclosure for Skriveri core and the bundled starter. Reports about older versions are welcome. During beta, fixes target the current beta line. Users on older betas should plan to upgrade. Backports to older lines are not guaranteed.

For a confirmed issue, the maintainer checks the earliest affected release and the current branch, tests the fix against the relevant drivers and clients and coordinates disclosure with the reporter. The advisory should name the affected range, fixed version and any available mitigation. If the range is uncertain, identify which releases were actually tested. Report upstream dependency issues privately to their maintainers too.

See [deployment checks](docs/security.md) for defaults and verification.
