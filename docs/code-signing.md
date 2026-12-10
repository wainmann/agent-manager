# Code signing policy

Free code signing provided by [SignPath.io](https://signpath.io), certificate by [SignPath Foundation](https://signpath.org)

Only Windows binaries (`agent-manager.exe`, amd64 and arm64) built from this
repository by the project's GitHub Actions release workflow are signed under
this policy. Each release signing request requires approval by a maintainer.

## Team roles

- Committers and reviewers are the people with write access listed in
  [MAINTAINERS.md](../MAINTAINERS.md), the maintainer and collaborators.
- Approvers are the maintainers listed in [MAINTAINERS.md](../MAINTAINERS.md).

[Governance](../GOVERNANCE.md) defines access and review responsibilities.

## Privacy

agent-manager automatically contacts GitHub to check releases and retrieve the
project's message feed. Depending on the installation method, it also checks
package availability through Homebrew, Scoop, the Arch User Repository, or
mise. These requests expose the connection's IP address and standard request
metadata to the receiving services. They do not include session contents or
prompts. agent-manager does not send analytics or crash reports.

User-requested operations can make additional network connections, including
updates and provenance verification, dependency installation, SSH connections,
and issue submission. Managed agent CLIs and configured hooks can contact their
own services under their own privacy policies and user configuration.

Service privacy policies include [GitHub](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement),
[Homebrew](https://docs.brew.sh/Analytics#data),
and [Arch Linux](https://terms.archlinux.org/docs/privacy-policy/).
