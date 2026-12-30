"""Step 6: `pa recall` when the meaning search is off."""
from s6b_helper import REMOTE, S6BCase, reasons

Q = S6BCase.QUERY


def line(reason):
    return "mode: word only (meaning off: %s)" % reason


class Base(S6BCase):
    def fixture(self, **config):
        if config:
            self.config(**config)
        self.root = self.session()
        self.p = self.prefix(self.project_id())
        self.db = self.crane_index(self.root)

    def search(self, *extra, patterns=(Q,), **env):
        first, rest = self.recall(*patterns, "--project", self.p, *extra, **env).split("\n", 1)
        return first, rest

    def word(self, patterns=(Q,)):
        rest = self.search("--mode", "word", patterns=patterns)[1]
        self.assertTrue(rest)
        return rest


class FailedCall(Base):
    def failed(self, reason, stub=None, **env):
        w = self.word()
        self.assertEqual(self.search(**env), (line(reason), w))
        self.assertEqual(reasons(self), [reason])
        self.assertNotIn("job_id", self.events("embed_fail")[0])
        if stub:
            self.assertLessEqual(len(stub.requests), 1)

    def test_S6B6_A_service_off(self):
        self.fixture()
        self.failed("embed_unreachable")

    def test_S6B6_A_status_500(self):
        self.fixture()
        self.failed("embed_bad_answer", self.crane_stub(status=500))

    def test_S6B6_A_timeout(self):
        self.fixture()
        self.failed("embed_timeout", self.crane_stub(delay=1.5), PA_EMBED_TIMEOUT_S="1")

    def test_S6B6_A_vector_of_1023_numbers(self):
        self.fixture()
        stub = self.stub()
        data = ('{"embeddings":[[%s]]}' % ",".join(["1"] * 1023)).encode()
        stub.answer = lambda body: (200, data)
        self.failed("embed_bad_answer", stub)

    def test_S6B6_A_two_patterns_one_request(self):
        self.fixture()
        patterns = (Q, "port gear")
        w = self.word(patterns)
        stub = self.crane_stub(status=500)
        self.assertEqual(self.search(patterns=patterns), (line("embed_bad_answer"), w))
        self.assertEqual((len(stub.requests), reasons(self)), (1, ["embed_bad_answer"]))

    def test_S6B6_B_no_hit_with_service_off(self):
        self.fixture()
        self.assertEqual(self.recall("zebra", "--project", self.p), "0 hits\n")


class NoCall(Base):
    def config_off(self, *extra):
        self.fixture(meaning_search=False)
        stub = self.crane_stub()
        w = self.word()
        self.assertEqual(self.search(*extra), (line("config_off"), w))
        self.assertEqual((stub.requests, reasons(self)), ([], []))

    def remote(self, *extra):
        self.fixture()
        stub = self.crane_stub()
        w = self.word()
        got = self.search(*extra, PA_EMBED_URL=REMOTE, **self.proxy_env(stub))
        self.assertEqual(got, (line("embed_remote_refused"), w))
        self.assertEqual((stub.requests, reasons(self)), ([], ["embed_remote_refused"]))

    def changed(self, *extra):
        self.fixture()
        stub = self.crane_stub()
        w = self.word()
        self.execute(self.db, "UPDATE meta SET v = 'old-model' WHERE k = 'model'")
        self.assertEqual(self.search(*extra), (line("model_changed"), w))
        self.assertEqual((stub.requests, reasons(self)), ([], []))

    def test_S6B6_C_config_off(self):
        self.config_off()

    def test_S6B6_C_address_not_loopback(self):
        self.remote()

    def test_S6B6_C_model_changed(self):
        self.changed()

    def test_S6B6_C_no_model_row_is_not_model_changed(self):
        self.fixture()
        self.crane_stub()
        self.execute(self.db, "DELETE FROM meta WHERE k = 'model'")
        self.assertNotIn("model_changed", self.search()[0])

    def test_S6B6_D_mode_meaning_service_off(self):
        self.fixture()
        w = self.word()
        self.assertEqual(self.search("--mode", "meaning"), (line("embed_unreachable"), w))

    def test_S6B6_D_mode_meaning_config_off(self):
        self.config_off("--mode", "meaning")

    def test_S6B6_D_mode_meaning_address_not_loopback(self):
        self.remote("--mode", "meaning")

    def test_S6B6_D_mode_meaning_model_changed(self):
        self.changed("--mode", "meaning")

    def test_R11_mode_word_wins_over_config_off(self):
        self.fixture(meaning_search=False)
        self.assertEqual(self.search("--mode", "word")[0], line("mode_word"))
