"""Example test of step 6 of s6b-meaning-recall (contract clauses S6B6-A to S6B6-D).

`pa recall` when the meaning search is off (LLD 9.2, 9.4). The fixture is `crane_index` of the helper. `W` is
the output of `--mode word` without its first line.

1. A failed query call (stub off, status 500, a wait past the timeout of 1 s) gives the first line
   `mode: word only (meaning off: {reason})`, the lines of `W`, exit 0 and one `embed_fail` line.
2. Reasons with no call: `config_off`, `embed_remote_refused` (the stub is the proxy and gets nothing),
   `model_changed`.
3. `--mode meaning` with the stub off prints the `word only` line and the lines of `W`.

The binary before this work prints `no_vectors` or has no meaning search. This file needs the merged work
s6a-word-recall and the steps 2 and 5.
"""
import unittest

from s6b_helper import REMOTE, S6BCase

LINE = "mode: word only (meaning off: %s)"


class S6B6Example(S6BCase):
    def fixture(self, **config):
        if config:
            self.config(**config)                      # before the first pa run
        self.root = self.session()
        self.p = self.prefix(self.project_id())
        self.db = self.crane_index(self.root)
        out = self.recall(self.QUERY, "--project", self.p, "--mode", "word")
        self.w = out.splitlines()[1:]
        self.assertEqual(len(self.w), 3)

    def search(self, *args, **env):
        lines = self.recall(self.QUERY, "--project", self.p, *args, **env).splitlines()
        return lines[0], lines[1:]

    def reasons(self):
        return [e.get("reason") for e in self.events("embed_fail")]

    def test_s6b6_the_service_is_off(self):
        self.fixture()
        first, rest = self.search()                    # the embed address is a dead port
        self.assertEqual(first, LINE % "embed_unreachable")
        self.assertEqual(rest, self.w)
        self.assertEqual(self.reasons(), ["embed_unreachable"])
        first, rest = self.search("--mode", "meaning")
        self.assertEqual((first, rest), (LINE % "embed_unreachable", self.w))

    def test_s6b6_a_bad_status_and_a_timeout(self):
        self.fixture()
        stub = self.crane_stub(status=500)
        self.assertEqual(self.search(), (LINE % "embed_bad_answer", self.w))
        self.assertEqual(len(stub.requests), 1)
        stub.status, stub.delay = 200, 1.5
        self.assertEqual(self.search(PA_EMBED_TIMEOUT_S="1"), (LINE % "embed_timeout", self.w))
        self.assertEqual(self.reasons(), ["embed_bad_answer", "embed_timeout"])

    def test_s6b6_config_off(self):
        self.fixture(meaning_search=False)
        stub = self.crane_stub()
        self.assertEqual(self.search(), (LINE % "config_off", self.w))
        self.assertEqual((stub.requests, self.reasons()), ([], []))

    def test_s6b6_an_address_that_is_not_loopback(self):
        self.fixture()
        stub = self.crane_stub()
        self.assertEqual(self.search()[0], "mode: hybrid (meaning index covers 4 of 5 messages)")
        before = len(stub.requests)
        got = self.search(PA_EMBED_URL=REMOTE, **self.proxy_env(stub))
        self.assertEqual(got, (LINE % "embed_remote_refused", self.w))
        self.assertEqual(len(stub.requests), before)   # nothing went to the proxy
        self.assertEqual(self.reasons(), ["embed_remote_refused"])

    def test_s6b6_a_changed_model_name(self):
        self.fixture()
        stub = self.crane_stub()
        self.execute(self.db, "UPDATE meta SET v = 'old-model' WHERE k = 'model'")
        self.assertEqual(self.search(), (LINE % "model_changed", self.w))
        self.assertEqual((stub.requests, self.reasons()), ([], []))


if __name__ == "__main__":
    unittest.main()
