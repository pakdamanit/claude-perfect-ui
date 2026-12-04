import unittest

from fa_translator import glossary
from fa_translator.markdown import translate_markdown
from fa_translator.persian import ZWNJ, polish


class PolishTests(unittest.TestCase):
    def test_diction_and_filler(self):
        self.assertEqual(polish("این ابزار مفید می‌باشد."), "این ابزار مفید است.")
        self.assertEqual(polish("فایل را ذخیره نمایید"), "فایل را ذخیره کنید")
        self.assertEqual(polish("بدون شک این روش بهتر است"), "این روش بهتر است")
        self.assertEqual(polish("جهت نصب"), "برای نصب")
        self.assertEqual(polish("در جهت باد"), "در جهت باد")          # direction stays direction

    def test_half_spaces(self):
        self.assertEqual(polish("نصب کننده به روز رسانی شد"), f"نصب{ZWNJ}کننده به{ZWNJ}روزرسانی شد")
        self.assertEqual(polish("آنها رفته اند"), f"آنها رفته{ZWNJ}اند")
        self.assertEqual(polish("سریع تر"), f"سریع{ZWNJ}تر")

    def test_numbers_and_quotes(self):
        self.assertEqual(polish("حدود 0.2 ثانیه و 72% مصرف"), "حدود ۰٫۲ ثانیه و ۷۲٪ مصرف")
        self.assertEqual(polish("X12 را اجرا کنید"), "X12 را اجرا کنید")   # placeholders untouched
        self.assertEqual(polish('دکمه "ذخیره" را بزنید'), "دکمه «ذخیره» را بزنید")
        self.assertEqual(polish("هوک‌ها :"), "هوک‌ها:")


class GlossaryTests(unittest.TestCase):
    def test_terms_replace_literal_translations(self):
        self.assertIn("hooks", glossary.TERMS)
        out = translate_markdown("Remove the old hooks from the repo", lambda ss: ["ت " + s for s in ss])
        self.assertIn("هوک‌ها", out)
        self.assertIn("ریپو", out)
        self.assertNotIn("hooks", out)

    def test_code_wins_over_glossary(self):
        out = translate_markdown("Run `git push` now", lambda ss: ["ت " + s for s in ss])
        self.assertIn("`git push`", out)


if __name__ == "__main__":
    unittest.main()
