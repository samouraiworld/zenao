# Security Policy

## Supported Versions

Security fixes are applied to the active production trunk (`main`):

| Version / Branch | Supported          |
| ---------------- | ------------------ |
| `main`           | :white_check_mark: |
| Older commits    | :x:                |

## Reporting a Vulnerability

Please report suspected vulnerabilities privately rather than opening a public GitHub issue.

- **Email**: [security@samourai.world](mailto:security@samourai.world)
- **Expected Response**: Initial acknowledgment within **48 hours**, triage status within **5 business days**.

Please include:

- A clear description of the vulnerability and affected endpoints, components, or files
- Steps to reproduce or a minimal proof-of-concept
- Potential impact assessment

## Disclosure & Scope Guidelines

- Do not access, modify, or exfiltrate user data, payment records, or production databases.
- Automated scanning or brute-force traffic against production infrastructure is out of scope.
- Never commit secrets, `.env` files, or API credentials in pull requests or issue reports.
