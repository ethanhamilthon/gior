"""Basic interactive smoke with a real pseudo-terminal and disposable home."""
import fcntl, os, pty, select, signal, struct, subprocess, tempfile, termios, time

with tempfile.TemporaryDirectory() as home:
    master,slave=pty.openpty()
    def size(rows,cols):
        fcntl.ioctl(master,termios.TIOCSWINSZ,struct.pack('HHHH',rows,cols,0,0))
    size(30,90)
    env={**os.environ,'GIOR_HOME':home,'TERM':'xterm-256color','NO_COLOR':'1'}
    proc=subprocess.Popen(['bin/gior'],stdin=slave,stdout=slave,stderr=slave,env=env)
    os.close(slave)
    def expect(text):
        buf=b''
        limit=time.monotonic()+6
        while text not in buf and time.monotonic()<limit:
            if select.select([master],[],[],.1)[0]:
                data=os.read(master,65536)
                if not data: break
                buf+=data
                if b'\x1b]11;' in data: os.write(master,b'\x1b]11;rgb:0000/0000/0000\x1b\\')
                if b'\x1b[6n' in data: os.write(master,b'\x1b[1;1R')
        assert text in buf,(text,buf[-400:])
    try:
        expect(b'CTX')
        os.write(master,'я'.encode());expect('я'.encode()+b'\x1b[0m')
        os.write(master,b'\x1b[D');expect(b'\x1b[1D')
        os.write(master,b'\x1b[C');expect(b'\x1b[1C')
        os.write(master,b'\x7f');expect(b'\x1b[0m\x1b[1D')
        os.write(master,b'/resume\r');expect(b'No sessions')
        os.write(master,b'\x1b');time.sleep(.25)
        size(16,45);proc.send_signal(signal.SIGWINCH);time.sleep(.15)
        os.write(master,b'/quit\r')
        # Drain redraws until bracketed paste is disabled; small PTY buffers can block exit.
        expect(b'\x1b[?2004l')
        assert proc.wait(timeout=5)==0
        print('TTY smoke passed')
    finally:
        if proc.poll() is None: proc.kill();proc.wait()
        os.close(master)
