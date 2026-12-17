# Security

Report vulnerabilities privately through the CasperLab support desk in the [customer portal](https://lk.casperlab.ru/). Include the package version, platform and a minimal reproduction with dummy data. Do not post live credentials, signed download URLs, personal data or Terraform state in issues.

Use a separate, least-privilege token for each integration. Keep tokens out of repositories, command arguments and logs. Revoke exposed tokens in the portal. Run live tests only against your own test account. Check the current state after a failed write before retrying. Store downloads in a restricted directory. File transfers are buffered in memory.

Security fixes target the 1.x release line. Update to the latest reviewed patch release.
