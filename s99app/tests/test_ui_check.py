# s99app/tests/test_ui_check.py
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(os.environ['S99APP_DIR'], 'ui/ui-check.sh')


class UICheckTests(unittest.TestCase):
    def reject(self, *options):
        result = subprocess.run(
            ['bash', str(SCRIPT), '--name', 'argument-test', '--address', 'http://127.0.0.1:1', *options],
            capture_output=True, text=True, timeout=5,
        )
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertNotIn('OK: DISPLAY=', result.stdout)
        return result.stderr

    def test_missing_session_source_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            self.assertIn('no isolated session directory', self.reject('--session-dir', str(Path(directory) / 'missing')))

    def test_keep_session_preserves_existing_destinations(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            saved = root / 'saved'
            saved.mkdir()
            marker = saved / 'marker'
            marker.write_text('preserve')
            dangling = root / 'dangling'
            dangling.symlink_to(root / 'missing')
            for destination in (saved, marker, dangling):
                with self.subTest(destination=destination.name):
                    self.assertIn('destination already exists', self.reject('--keep-session', str(destination)))
            self.assertEqual(marker.read_text(), 'preserve')
            self.assertTrue(dangling.is_symlink())


if __name__ == '__main__':
    unittest.main()
