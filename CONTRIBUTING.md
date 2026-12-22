# Contributing

We welcome bug fixes, features, and documentation improvements.

## Reporting Bugs

Search [existing issues](https://github.com/joelzwarrington/planner/issues) to see if your bug has already been reported. If not found, [create a new issue](https://github.com/joelzwarrington/planner/issues/new) with:

- A concise title and description
- Steps to reproduce the issue
- Expected behaviour
- Version of `planner` or `plannerd` (from `planner --version` or `plannerd --version`)
- Any error messages shown in outputs

Leave out anything private from your `todo.txt` and `calendar.txt`.

## Features

It's suggested you open a [discussion](https://github.com/joelzwarrington/planner/discussions/new?category=ideas) first for feedback before coding, but pull requests _may_ be accepted without prior discussion.

## Pull Requests

- Include tests for new functionality
- Run `task check` (requires [Task](https://taskfile.dev))
- Use [conventional commits](https://www.conventionalcommits.org/) (see `.gitmessage` for our format, and run `git config commit.template .gitmessage` to start from it)
- Keep PRs focused on one change
- Reference related issues

## Releases

Pushing a tag such as `v1.2.0` runs the checks, publishes a release and tests installing it:

```sh
git tag v1.2.0
git push origin v1.2.0
```

To try the build without publishing, run `goreleaser release --snapshot --clean`, which writes to `dist`.

## Questions

- Usage: [Discussions Q&A](https://github.com/joelzwarrington/planner/discussions/new?category=q-a)
- Development: Ask in your PR or issue

---

By contributing, you agree your content is authored by you and can be provided under the project's [MIT license](LICENSE).

♥ [@joelzwarrington](https://github.com/joelzwarrington)
