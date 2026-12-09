"""Exercise the compiled KeyBox CLI through a real Linux pseudo-terminal."""

import errno
import fcntl
import os
import pty
import select
import signal
import subprocess
import sys
import tempfile
import termios
import time
import unittest
from pathlib import Path


KEYBOX = str(Path("bin/keybox").resolve())
PASSPHRASE = b"keybox-terminal-test-only"
TIMEOUT = 15


class Terminal:
    def __init__(self, args, payload=b""):
        self.args = args
        self.payload = payload
        self.transcript = bytearray()
        self.consumed = 0

    def __enter__(self):
        self.input_file = tempfile.TemporaryFile()
        self.input_file.write(self.payload)
        self.input_file.seek(0)
        self.master, slave = pty.openpty()

        def attach_terminal():
            os.setsid()
            fcntl.ioctl(slave, termios.TIOCSCTTY, 0)

        try:
            self.process = subprocess.Popen(
                [KEYBOX, *self.args],
                stdin=self.input_file,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                pass_fds=(slave,),
                preexec_fn=attach_terminal,
            )
        except BaseException:
            os.close(self.master)
            self.input_file.close()
            raise
        finally:
            os.close(slave)
        return self

    def __exit__(self, *_):
        if self.process.poll() is None:
            self.process.kill()
            self.process.communicate()
        os.close(self.master)
        self.input_file.close()

    def _read_terminal(self):
        try:
            chunk = os.read(self.master, 4096)
        except OSError as error:
            if error.errno != errno.EIO:
                raise
            return False
        self.transcript.extend(chunk)
        return bool(chunk)

    def echo_enabled(self):
        return bool(termios.tcgetattr(self.master)[3] & termios.ECHO)

    def expect_password_prompt(self, prompt):
        deadline = time.monotonic() + TIMEOUT
        while (index := self.transcript.find(prompt, self.consumed)) < 0:
            remaining = max(0, deadline - time.monotonic())
            if not select.select([self.master], [], [], remaining)[0] or not self._read_terminal():
                raise AssertionError("passphrase prompt did not appear")
        self.consumed = index + len(prompt)
        while self.echo_enabled():
            if time.monotonic() >= deadline:
                raise AssertionError("terminal echo was not disabled")
            time.sleep(0.01)

    def enter_password(self, prompt, password):
        self.expect_password_prompt(prompt)
        os.write(self.master, password + b"\n")

    def finish(self):
        stdout, stderr = self.process.communicate(timeout=TIMEOUT)
        while select.select([self.master], [], [], 0)[0] and self._read_terminal():
            pass
        return self.process.returncode, stdout, stderr


class PassphraseCLI(unittest.TestCase):
    def encrypt(self, args, payload):
        with Terminal(["encrypt", "--passphrase", *args], payload) as terminal:
            terminal.enter_password(b"Passphrase: ", PASSPHRASE)
            terminal.enter_password(b"Confirm passphrase: ", PASSPHRASE)
            code, stdout, stderr = terminal.finish()
            self.assertEqual(code, 0)
            self.assertFalse(stderr)
            self.assertNotIn(PASSPHRASE, terminal.transcript)
            self.assertNotIn(PASSPHRASE, stdout)
            return stdout

    def decrypt(self, args, payload, password):
        with Terminal(["decrypt", "--passphrase", *args], payload) as terminal:
            terminal.enter_password(b"Passphrase: ", password)
            code, stdout, stderr = terminal.finish()
            self.assertNotIn(password, terminal.transcript)
            self.assertNotIn(password, stdout + stderr)
            return code, stdout, stderr

    def test_armored_text_and_wrong_passphrase(self):
        text = "KeyBox 密码模式\n".encode()
        ciphertext = self.encrypt(["--armor"], text)
        self.assertTrue(ciphertext.startswith(b"-----BEGIN AGE ENCRYPTED FILE-----"))
        self.assertEqual(self.decrypt([], ciphertext, PASSPHRASE), (0, text, b""))
        code, stdout, stderr = self.decrypt([], ciphertext, b"incorrect-test-passphrase")
        self.assertEqual(code, 1)
        self.assertEqual(stdout, b"")
        self.assertIn(b"wrong passphrase", stderr)

    def test_binary_file(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source.bin"
            encrypted = Path(directory) / "secret.age"
            restored = Path(directory) / "restored.bin"
            source.write_bytes(bytes(range(256)) * 512)
            self.assertEqual(self.encrypt(["-o", encrypted, source], b""), b"")
            self.assertTrue(encrypted.read_bytes().startswith(b"age-encryption.org/v1\n"))
            self.assertEqual(self.decrypt(["-o", restored, encrypted], b"", PASSPHRASE), (0, b"", b""))
            self.assertEqual(source.read_bytes(), restored.read_bytes())

    def test_confirmation_mismatch(self):
        with Terminal(["encrypt", "--passphrase"], b"example") as terminal:
            terminal.enter_password(b"Passphrase: ", PASSPHRASE)
            terminal.enter_password(b"Confirm passphrase: ", b"different")
            code, stdout, stderr = terminal.finish()
            self.assertEqual((code, stdout), (1, b""))
            self.assertIn(b"passphrases do not match", stderr)
            self.assertNotIn(PASSPHRASE, terminal.transcript)

    def test_no_terminal_rejects_piped_passphrase(self):
        result = subprocess.run(
            [KEYBOX, "encrypt", "--passphrase"], input=PASSPHRASE,
            capture_output=True, start_new_session=True, timeout=TIMEOUT,
        )
        self.assertEqual((result.returncode, result.stdout), (1, b""))
        self.assertIn(b"requires an interactive terminal", result.stderr)
        self.assertNotIn(PASSPHRASE, result.stderr)

    def test_interrupt_restores_terminal_echo(self):
        with Terminal(["encrypt", "--passphrase"]) as terminal:
            terminal.expect_password_prompt(b"Passphrase: ")
            terminal.process.send_signal(signal.SIGINT)
            self.assertEqual(terminal.finish(), (130, b"", b""))
            self.assertTrue(terminal.echo_enabled())


if __name__ == "__main__":
    if len(sys.argv) > 1:
        KEYBOX = str(Path(sys.argv.pop(1)).resolve())
    unittest.main(verbosity=2)
