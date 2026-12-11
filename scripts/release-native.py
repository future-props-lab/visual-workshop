"""Package the current Go application; no account or business state is included."""
from pathlib import Path
import os,subprocess,sys
root=Path(__file__).resolve().parents[1]
core=(root/'.runtime/core-source').resolve()
tools=os.environ.get('FPL_MEDIA_TOOL_DIRECTORY')
if not tools:raise SystemExit('Set FPL_MEDIA_TOOL_DIRECTORY to the explicit FFmpeg/ffprobe input directory')
subprocess.run(['python3',str(core/'scripts/package-native.py'),'--application-root',str(root),'--media-tool-directory',tools,*sys.argv[1:]],check=True)
