"""Keep a disk reserve for the running service throughout offline replays."""
from pathlib import Path
import os,signal,shutil,subprocess,sys,time

HERE=Path(__file__).resolve().parent
root=Path(os.environ['TT_BUILD_DIR'])
if root!=Path(os.environ['GOCACHE']).parent or root.name[:6]!='build-':
    raise ValueError('use a private build directory')
if shutil.disk_usage(root).free<=6*2**30:
    raise ValueError('not enough space to start')
def cancelled(signum,frame):
    raise KeyboardInterrupt

for sig in (signal.SIGHUP,signal.SIGINT,signal.SIGTERM):
    signal.signal(sig,cancelled)
with subprocess.Popen([sys.executable,'-IB',str(HERE/'capture.py'),sys.argv[1]],start_new_session=True) as worker:
    try:
        while worker.poll() is None:
            if shutil.disk_usage(root).free<=4.25*2**30:
                raise ValueError('disk reserve')
            time.sleep(.5)
        if worker.returncode:
            raise ValueError('historical replay failed')
    finally:
        if worker.poll() is None:
            try:
                os.killpg(worker.pid,signal.SIGTERM)
            except ProcessLookupError:
                pass
