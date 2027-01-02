from PIL import Image, ImageDraw, ImageFont
import sys, unicodedata
path,out,cols,rows=sys.argv[1],sys.argv[2],int(sys.argv[3]),int(sys.argv[4])
raw=open(path,'rb').read().decode('utf-8','replace')
font_path='/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf'
font=ImageFont.truetype(font_path,16)
cellw,cellh=12,20
fg=(225,229,238); bg=(0,0,0); bold=False; x=y=0; saved=(0,0); cells={}
def reset():
 global fg,bg,bold
 fg=(225,229,238); bg=(0,0,0); bold=False
def color256(n):
 if n<16:
  table=[(0,0,0),(205,49,49),(13,188,121),(229,229,16),(36,114,200),(188,63,188),(17,168,205),(229,229,229),(102,102,102),(241,76,76),(35,209,139),(245,245,67),(59,142,234),(214,112,214),(41,184,219),(255,255,255)]
  return table[n]
 if n<232:
  v=n-16; levels=[0,95,135,175,215,255]; return levels[v//36],levels[(v//6)%6],levels[v%6]
 q=8+(n-232)*10; return q,q,q
def sgr(p):
 global fg,bg,bold
 vals=[int(q) if q and q.isdigit() else 0 for q in p.split(';')] if p else [0]
 i=0
 while i<len(vals):
  v=vals[i]
  if v==0: reset()
  elif v==1: bold=True
  elif v==22: bold=False
  elif v==39: fg=(225,229,238)
  elif v==49: bg=(0,0,0)
  elif 30<=v<=37: fg=color256(v-30)
  elif 90<=v<=97: fg=color256(v-90+8)
  elif 40<=v<=47: bg=color256(v-40)
  elif 100<=v<=107: bg=color256(v-100+8)
  elif v in (38,48) and i+1<len(vals):
   target='fg' if v==38 else 'bg'
   if vals[i+1]==2 and i+4<len(vals):
    c=tuple(max(0,min(255,n)) for n in vals[i+2:i+5]); i+=4
   elif vals[i+1]==5 and i+2<len(vals): c=color256(vals[i+2]); i+=2
   else: c=None
   if c is not None:
    if target=='fg': fg=c
    else: bg=c
  i+=1
def put(ch):
 global x,y
 if ch=='\n': y=min(rows-1,y+1); x=0; return
 if ch=='\r': x=0; return
 if ch=='\b': x=max(0,x-1); return
 if ch=='\t': x=min(cols-1,((x//8)+1)*8); return
 if ord(ch)<32 or ord(ch)==127:return
 cells[(x,y)]=(ch,fg,bg,bold)
 width=2 if unicodedata.east_asian_width(ch) in 'WF' else 1
 x+=width
 if x>=cols: x=cols-1
idx=0
while idx<len(raw):
 ch=raw[idx]
 if ch=='\x1b':
  idx+=1
  if idx<len(raw) and raw[idx]=='[':
   idx+=1; start=idx
   while idx<len(raw) and not ('@'<=raw[idx]<='~'): idx+=1
   if idx>=len(raw):break
   final=raw[idx]; params=raw[start:idx]; idx+=1
   private=params.startswith('?'); clean=params.lstrip('?')
   vals=[int(v) if v.isdigit() else 0 for v in clean.split(';')] if clean else [0]
   if final=='m': sgr(clean)
   elif final in ('H','f'):
    y=max(0,min(rows-1,(vals[0] or 1)-1)); x=max(0,min(cols-1,(vals[1] if len(vals)>1 and vals[1] else 1)-1))
   elif final=='A': y=max(0,y-(vals[0] or 1))
   elif final=='B': y=min(rows-1,y+(vals[0] or 1))
   elif final=='C': x=min(cols-1,x+(vals[0] or 1))
   elif final=='D': x=max(0,x-(vals[0] or 1))
   elif final=='G': x=max(0,min(cols-1,(vals[0] or 1)-1))
   elif final=='d': y=max(0,min(rows-1,(vals[0] or 1)-1))
   elif final=='J':
    modej=vals[0]
    for cx,cy in list(cells):
     if modej in (2,3) or (modej==0 and (cy>y or (cy==y and cx>=x))) or (modej==1 and (cy<y or (cy==y and cx<=x))): cells.pop((cx,cy),None)
   elif final=='K':
    modek=vals[0]
    for xx in range(cols):
     if modek==2 or (modek==0 and xx>=x) or (modek==1 and xx<=x): cells.pop((xx,y),None)
   elif final=='X':
    for xx in range(x,min(cols,x+(vals[0] or 1))): cells.pop((xx,y),None)
   elif final=='P':
    count=max(1,vals[0] or 1)
    old=cells.copy()
    for key in list(cells):
     if key[1]==y and key[0]>=x: cells.pop(key,None)
    for (cx,cy),cell in old.items():
     if cy==y and x<=cx<cols-count: cells[(cx-count,cy)]=cell
     elif cy!=y: cells[(cx,cy)]=cell
   elif final in ('L','M'):
    count=max(1,vals[0] or 1)
    old=cells.copy()
    for key in list(cells):
     if key[1]>=y: cells.pop(key,None)
    for (cx,cy),cell in old.items():
     if cy<y: cells[(cx,cy)]=cell
     elif final=='L' and cy+count<rows: cells[(cx,cy+count)]=cell
     elif final=='M' and cy-count>=y: cells[(cx,cy-count)]=cell
   elif final=='s': saved=(x,y)
   elif final=='u': x,y=saved
   elif final=='r': pass
  elif idx<len(raw) and raw[idx]==']':
   idx+=1
   while idx<len(raw) and raw[idx] not in ('\x07','\x1b'): idx+=1
   if idx<len(raw) and raw[idx]=='\x1b': idx+=1
   if idx<len(raw) and raw[idx]=='\\': idx+=1
   elif idx<len(raw):idx+=1
  elif idx<len(raw): idx+=1
  continue
 put(ch); idx+=1
im=Image.new('RGB',(cols*cellw,rows*cellh),(0,0,0)); d=ImageDraw.Draw(im)
for (cx,cy),(ch,cfg,cb,b) in cells.items():
 xx,yy=cx*cellw,cy*cellh
 if cb!=(0,0,0): d.rectangle((xx,yy,xx+cellw-1,yy+cellh-1),fill=cb)
 d.text((xx,yy),ch,font=font,fill=cfg,stroke_width=1 if b else 0,stroke_fill=cfg)
im.save(out)
print(f'rendered real ANSI {cols}x{rows} => {out} ({im.width}x{im.height}); cells={len(cells)}')
