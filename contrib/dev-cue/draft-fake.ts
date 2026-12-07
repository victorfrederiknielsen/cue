// A fake GitHub for the tests of the draft PR (docs/specs/cue-6.2.md): one PR, its
// comments, its body, and the GraphQL call that marks it ready. It calls fakeGithub from the
// kit, which holds the GraphQL route and the PATCH route of a comment. Used by lib.test.ts,
// plan.test.ts, and build.test.ts. It is not part of any gate.
import { fakeGithub, type GithubFake } from "./.cue/github.ts";

export const API = "https://api.github.com/repos/acme/cue";
export const AUTHOR = "cue-app[bot]";

export type DraftHub = ReturnType<typeof draftHub>;

/**
 * The PR of a branch, on GitHub. number is the PR's number. Change the fields of the result to
 * change the answers: `pr` (the PR), `comments`, `exists` (a PR is open already: POST /pulls
 * answers 422), `readyFails` (the GraphQL answer holds errors), and `listHeadRepo` (the head
 * repository in the list of open PRs). `edited` holds the bodies of the PATCH calls on comments.
 */
export function draftHub(o: { branch: string; number?: number; draft?: boolean }): GithubFake {
  return fakeGithub({ repo: "acme/cue", branch: o.branch, number: o.number, draft: o.draft, author: AUTHOR });
}

/** A comment by a person, as GitHub lists it. */
export const personComment = (login: string, body: string, id = 900) => ({
  id, body, user: { login, type: "User" }, created_at: "2026-11-01T00:00:00Z", updated_at: "2026-11-01T00:00:00Z",
});
