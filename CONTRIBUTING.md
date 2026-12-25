# Development

See [DEVELOPMENT.md](DEVELOPMENT.md) to see how to develop and release builds.

# How to contribute

Create a [pull request](https://github.com/luskaner/ageServer/pulls) with your code towards the main branch
following standard Golang conventions, you will be guided to adapt it or the assignee will do.

## Signed commits

Sign every commit of your pull request (GPG, SSH or S/MIME), so that GitHub lists it as `Verified`.
Unsigned commits are not merged. GitHub describes how to set up signing in
[About commit signature verification](https://docs.github.com/en/authentication/managing-commit-signature-verification/about-commit-signature-verification).
If you have already pushed unsigned commits, rewrite them with
`git rebase --exec 'git commit --amend --no-edit -S' <base branch>` and force-push your branch.
