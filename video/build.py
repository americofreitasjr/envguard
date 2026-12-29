# Gera compositions/captions.html e index.html a partir do roteiro e das vozes.
import re, subprocess, json
scenes=[('hook',6.2),('cipher',6.4),('install',8),('setup',7.8),('recovery',6.4),('init',8.8),('run',8.4),('approve',8.6),('vault',7.2),('outro',5.8)]
VO=0.4
rows=[l for l in open('SCRIPT.md') if re.match(r'\| [01]\d ',l)]
assert len(rows)==len(scenes)
spoken={sid:[c.strip() for c in r.split('|')][2] for (sid,_),r in zip(scenes,rows)}
MERGE=[('ponto env','.env'),('O env guard guarda','O EnvGuard guarda'),('env guard ínit','envguard init'),('env guard run','envguard run'),('env guard','envguard'),
       ('Passo um','Passo 1'),('Passo dois','Passo 2'),('Passo três','Passo 3'),('Passo quatro','Passo 4'),('péquidj djêison','package.json'),
       ('côrl','curl'),('quê érre','QR'),('ésse ésse agá','SSH')]
LIGA={'de','do','da','o','a','os','as','e','com','se','que','num','no','na','para'}
def tokens(text):
    words=text.split(); out=[]; i=0
    while i<len(words):
        hit=None
        for a,b in MERGE:
            n=len(a.split())
            seg=' '.join(words[i:i+n]); core=seg.rstrip('.,:')
            if core.lower()==a.lower():
                hit=(n,(b if seg[0]!='E' else 'EnvGuard')+seg[len(core):]); break
        if hit: out.append(hit[1]); i+=hit[0]
        else: out.append(words[i]); i+=1
    return out, len(words)
def dur(f): return float(subprocess.check_output(['ffprobe','-v','error','-show_entries','format=duration','-of','csv=p=0',f]).decode())
groups=[]; t0=0; audio=[]
for sid,d in scenes:
    f=f'assets/voice/{sid}.wav'; D=dur(f); start=t0+VO
    audio.append((sid,start,D))
    toks,_=tokens(spoken[sid])
    # peso por caractere da fala original, pausas na pontuação
    spk=[]
    for tk in toks:
        orig=tk
        for a,b in MERGE:
            if tk.rstrip('.,:').lower()==b.lower(): orig=a
        spk.append(len(orig)+1)
    pause=[0.35 if tk.endswith('.') else 0.3 if tk.endswith(':') else 0.2 if tk.endswith(',') else 0 for tk in toks]
    T=D-0.15; c=(T-sum(pause))/sum(spk); t=start+0.05; times=[]
    for w,p in zip(spk,pause):
        times.append((t,t+w*c)); t+=w*c+p
    # frases: quebra em . e : ; vírgula só separa se os dois lados tiverem 3+ palavras
    clauses=[]; cur=[]
    for i,tk in enumerate(toks):
        cur.append(i)
        if tk[-1]=='.' or i==len(toks)-1: clauses.append(cur); cur=[]
        elif tk[-1] in ',:': clauses.append(cur+['soft']); cur=[]
    merged=[]
    for c in clauses:
        soft = c[-1]=='soft'; c=[x for x in c if x!='soft']
        if merged and merged[-1][1] and (len(c)<3 or len(merged[-1][0])<3) and len(merged[-1][0])+len(c)<=6:
            merged[-1]=(merged[-1][0]+c, soft)
        else: merged.append((c, soft))
    import math
    for c,_ in merged:
        n=math.ceil(len(c)/6); size=math.ceil(len(c)/n)
        k=0
        while k<len(c):
            e=min(k+size,len(c))
            # não termina a linha em palavra curta de ligação
            while e<len(c) and e-k>2 and toks[c[e-1]].lower() in LIGA: e-=1
            part=c[k:e]; k=e
            groups.append((' '.join(toks[j] for j in part), times[part[0]][0], times[part[-1]][1]))
    t0+=d
total=round(t0,2)
# legendas
divs=[]; js=[]
for i,(txt,a,b) in enumerate(groups):
    nxt=groups[i+1][1] if i+1<len(groups) else b+0.6
    end=min(b+0.5, nxt-0.02)
    txt=txt.rstrip(',:') if txt.endswith((',',':')) else txt
    divs.append(f'    <div class="cap" id="cap-{i}"><span>{txt}</span></div>')
    js.append(f'    show("#cap-{i}", {a:.2f}, {end:.2f});')
cap=f'''<template>
  <style>
    #root {{ position: absolute; inset: 0; pointer-events: none; }}
    .cap {{ position: absolute; left: 0; right: 0; bottom: 56px; text-align: center; opacity: 0; visibility: hidden; }}
    .cap span {{ display: inline-block; background: rgba(255,255,255,.94); color: #101828; font: 700 46px Inter, sans-serif; padding: 10px 26px;
      border-radius: 12px; box-shadow: 0 6px 20px rgba(16,24,40,.12); }}
  </style>
  <div id="root" data-composition-id="captions" data-width="1920" data-height="1080">
{chr(10).join(divs)}
  </div>
  <script>
    const tl = gsap.timeline({{ paused: true }});
    const show = (sel, a, b) => {{
      tl.set(sel, {{ visibility: "visible" }}, a);
      tl.fromTo(sel, {{ opacity: 0 }}, {{ opacity: 1, duration: 0.12, ease: "power2.out", immediateRender: false }}, a);
      tl.to(sel, {{ opacity: 0, duration: 0.12, ease: "power2.in" }}, b - 0.12);
      tl.set(sel, {{ opacity: 0, visibility: "hidden" }}, b);
    }};
{chr(10).join(js)}
    window.__timelines["captions"] = tl;
  </script>
</template>
'''
open('compositions/captions.html','w').write(cap)
st={}; t=0
for sid,d in scenes: st[sid]=round(t,2); t+=d
hosts=[]
for sid,d in scenes:
    hosts.append(f'      <div id="{sid}" data-composition-id="{sid}" data-composition-src="compositions/{sid}.html" data-start="{st[sid]}" data-duration="{d}" data-track-index="0" data-track-kind="graphics" data-width="1920" data-height="1080"></div>')
hosts.append(f'      <div id="captions" data-composition-id="captions" data-composition-src="compositions/captions.html" data-start="0" data-duration="{total}" data-track-index="1" data-track-kind="captions" data-width="1920" data-height="1080"></div>')
for sid,a,D in audio:
    hosts.append(f'      <audio id="vo-{sid}" src="assets/voice/{sid}.wav" data-start="{a:.2f}" data-duration="{D:.2f}" data-track-index="2" data-volume="1"></audio>')
sfx=[('whoosh',st['setup']+2.0),('pop',st['setup']+4.8),('whoosh-short',st['recovery']+2.0),('click',st['init']+4.25),('whoosh-short',st['run']+4.3),('pop',st['run']+5.3),
     ('click',st['approve']+1.65),('pop',st['approve']+2.75),('click',st['approve']+6.55),('impact-bass-1',st['outro']+0.85)]
for i,(n,a) in enumerate(sorted(sfx,key=lambda x:x[1])):
    D=dur(f'assets/sfx/{n}.mp3')
    lane=4 if n=='pop' else 3
    hosts.append(f'      <audio id="sfx-{i}" src="assets/sfx/{n}.mp3" data-start="{a:.2f}" data-duration="{D:.2f}" data-track-index="{lane}" data-volume="0.5"></audio>')
html=f'''<!doctype html>
<html lang="pt-BR">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=1920, height=1080" />
    <script src="https://cdn.jsdelivr.net/npm/gsap@3.15.0/dist/gsap.min.js"></script>
    <style>
      * {{ margin: 0; padding: 0; box-sizing: border-box; }}
      html, body {{ margin: 0; width: 1920px; height: 1080px; overflow: hidden; background: #F2F4F7; }}
      #root {{ position: relative; width: 100%; height: 100%; font-family: Inter, sans-serif; }}
    </style>
  </head>
  <body>
    <div id="root" data-composition-id="main" data-start="0" data-duration="{total}" data-width="1920" data-height="1080">
{chr(10).join(hosts)}
    </div>
    <script>
      window.__timelines = window.__timelines || {{}};
      window.__timelines["main"] = gsap.timeline({{ paused: true }});
    </script>
  </body>
</html>
'''
open('index.html','w').write(html)
print('total',total); [print(f'{a:6.2f}-{b:6.2f} {t}') for t,a,b in groups]
