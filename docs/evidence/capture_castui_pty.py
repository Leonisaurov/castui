import fcntl, os, pty, select, signal, struct, sys, termios, time, tempfile
w,h,mode,out=map(str,sys.argv[1:5]); w=int(w);h=int(h)
initial_w,initial_h=(120,45) if mode=='f1-layout-editor-tiny' else (w,h)
m,s=pty.openpty(); fcntl.ioctl(s,termios.TIOCSWINSZ,struct.pack('HHHH',initial_h,initial_w,0,0)); pid=os.fork()
if pid==0:
 os.setsid(); fcntl.ioctl(s,termios.TIOCSCTTY,0)
 for fd in (0,1,2): os.dup2(s,fd)
 os.close(m); os.close(s); e=os.environ.copy(); e.pop('NO_COLOR', None); e.update({'CASTUI_PTY_EXPECT_SIZE':f'{initial_w}x{initial_h}','CASTUI_PTY_EXPECT_FINAL_SIZE':f'{w}x{h}','CASTUI_PTY_VISUAL_ONLY':'1','GOCACHE':'/workspace/.tools/castui-cache','GOPATH':'/workspace/.tools/castui-gopath','GOMODCACHE':'/workspace/.tools/castui-gopath/pkg/mod','GOMAXPROCS':'1','GOMEMLIMIT':'1GiB','TERM':'xterm-256color','COLORTERM':'truecolor'})
 test='TestPTYF2RemoteDesign' if mode.startswith('f2') else 'TestPTYF1SyntheticRokuPlayback'
 if mode.startswith('f2'):
  e['CASTUI_PTY_REMOTE']='1'
  if mode == 'f2-apps': e['CASTUI_PTY_REMOTE_APPS']='1'
  if mode.startswith('f2-text'):
   e['CASTUI_PTY_REMOTE_TEXT']='1'
   e['CASTUI_PTY_TEXT_INTERACT']='1'
   if mode == 'f2-text-long': e['CASTUI_PTY_REMOTE_TEXT_LONG']='1'
 else: e['CASTUI_PTY_PLAYBACK']='1'
 if mode.startswith('f1-workbench') or mode in ('f1-layout-editor','f1-layout-editor-tiny','f1-layout-editor-mouse','f1-layout-editor-save'): e['CASTUI_PTY_WORKBENCH']='1'
 if mode == 'f1-workbench-apps': e['CASTUI_PTY_WORKBENCH_APPS']='1'
 if mode=='f1-layout-editor': e['CASTUI_PTY_LAYOUT_EDITOR']='1'
 if mode=='f1-layout-editor-save': e['CASTUI_PTY_LAYOUT_EDITOR_SAVE']='1'; e['XDG_CONFIG_HOME']=tempfile.mkdtemp(prefix='castui-pty-editor-')
 if mode in ('f1-layout-editor','f1-layout-editor-mouse'): e['CASTUI_PTY_EMIT_FINAL_VIEW']='1'
 if mode=='f1-layout-editor-mouse': e['CASTUI_PTY_LAYOUT_EDITOR_MOUSE']='1'
 if mode=='f1-layout-editor-tiny': e['CASTUI_PTY_LAYOUT_EDITOR_TINY']='1'
 if mode == 'f1-workbench-files': e['CASTUI_PTY_WORKBENCH_INTERACT']='1'
 binary=os.environ.get('CASTUI_PTY_TEST_BIN', './.castui-tui-pty.test')
 os.execve(binary,[binary,'-test.v','-test.count=1','-test.run','^'+test+'$'],e)
os.close(s); data=bytearray(); end=time.time()+8
while time.time()<end:
 ready,_,_=select.select([m],[],[],0.1)
 if ready:
  try:data.extend(os.read(m,65536))
  except OSError:break
# keep the active screen before terminating test process
open(out,'wb').write(data)
try:
 if mode in ('f1-layout-editor','f1-layout-editor-tiny','f1-layout-editor-mouse','f1-layout-editor-save'):
  if mode.startswith('f1-layout-editor'):
   open(out+'.before.ansi','wb').write(bytes(data))
  os.write(m,b'e')
  time.sleep(0.25)
  if mode=='f1-layout-editor-mouse':
   mx=int(os.environ.get('CASTUI_PTY_MOUSE_X','0')); my=int(os.environ.get('CASTUI_PTY_MOUSE_Y','0'))
   if mx<1 or my<1: raise SystemExit('mouse editor capture requires positive screen coordinates')
   os.write(m,f'\x1b[<0;{mx};{my}M'.encode()); time.sleep(0.12)
   os.write(m,f'\x1b[<32;{mx+4};{my}M'.encode()); time.sleep(0.12)
   os.write(m,f'\x1b[<0;{mx+4};{my}m'.encode()); time.sleep(0.12)
   # Force a same-size PTY redraw so the saved post-interaction frame is a
   # complete terminal state, not a partial ANSI diff over the initial frame.
   fcntl.ioctl(m,termios.TIOCSWINSZ,struct.pack('HHHH',h,w,0,0))
   os.kill(pid,signal.SIGWINCH)
  elif mode=='f1-layout-editor': os.write(m,b'\x1b[B')
  elif mode=='f1-layout-editor-save':
   os.write(m,b'\x1b[B'); time.sleep(0.12)
   os.write(m,b'\x1b[C'); time.sleep(0.12)
   os.write(m,b'c')
  elif mode=='f1-layout-editor-tiny': os.write(m,b'\x1b[C')
  if mode=='f1-layout-editor-tiny':
   fcntl.ioctl(m,termios.TIOCSWINSZ,struct.pack('HHHH',h,w,0,0))
   os.kill(pid,signal.SIGWINCH)
 elif mode == 'f1-workbench-files': os.write(m,b'\x06\x1b[B\r')
 elif mode == 'f1-workbench-apps': pass
 elif mode.startswith('f2-text'): os.write(m,b'\x15Prueba\x7f')
 else: os.write(m,b'\t' if mode=='f2' else b'\x1b[C')
except OSError: pass
end=time.time()+(1.3 if mode.startswith('f1') else 0.5)
while time.time()<end:
 ready,_,_=select.select([m],[],[],0.1)
 if ready:
  try: data.extend(os.read(m,65536))
  except OSError: break
prefix=bytes(data); open(out,'wb').write(prefix)
if mode in ('f1-layout-editor-mouse','f1-layout-editor-save'): open(out,'wb').write(bytes(data))
if mode=='f1-layout-editor-tiny' and not (b'Esc cancela' in prefix or b'Esc cancel' in prefix):
 raise SystemExit('tiny editor did not visibly render its Escape cancellation instruction before input')
if mode=='f1-layout-editor-tiny':
 try: os.write(m,b'\x1b')
 except OSError: pass
 time.sleep(0.35)
try: os.write(m,b'\x03' if mode.startswith('f2-text') else b'q')
except OSError: pass
end=time.time()+8; st=None
while time.time()<end:
 ready,_,_=select.select([m],[],[],0.1)
 if ready:
  try: data.extend(os.read(m,65536))
  except OSError: break
 got,pst=os.waitpid(pid,os.WNOHANG)
 if got: st=pst; break
if st is None:
 try: os.kill(pid,signal.SIGTERM)
 except ProcessLookupError: pass
 try: _,st=os.waitpid(pid,0)
 except: st=0

while True:
 ready,_,_=select.select([m],[],[],0.1)
 if not ready: break
 try: data.extend(os.read(m,65536))
 except OSError: break
open(out+'.log','wb').write(bytes(data))
print(f'captured={out} bytes={len(prefix)} total={len(data)} size={w}x{h} mode={mode} alt_screen={b"?1049h" in data} exit={os.waitstatus_to_exitcode(st)} output_tail={bytes(data[-700:]).decode("utf8","replace")}')
os.close(m)
