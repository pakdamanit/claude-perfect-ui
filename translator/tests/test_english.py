import unittest

from fa_translator.english import expand_contractions as ex


class ContractionTests(unittest.TestCase):
    def test_expands(self):
        self.assertEqual(ex("Tests pass, but I haven't checked it."), "Tests pass, but I have not checked it.")
        self.assertEqual(ex("If you'd like, I can't. It's fine, we'll see."), "If you would like, I cannot. It is fine, we will see.")
        self.assertEqual(ex("Won’t work, doesn’t matter"), "will not work, does not matter")

    def test_git_push(self):
        from fa_translator.english import prepare
        self.assertEqual(prepare("Should I push them to the repo? The branch is pushed."),
                         "Should I upload them to the repo? The branch is uploaded.")
        self.assertEqual(prepare("Push your changes, then push to main."), "Upload your changes, then upload to main.")
        self.assertEqual(prepare("Push the button harder"), "Push the button harder")

    def test_keeps_possessives(self):
        self.assertEqual(ex("Hamed's repo and today's features"), "Hamed's repo and today's features")


if __name__ == "__main__":
    unittest.main()
