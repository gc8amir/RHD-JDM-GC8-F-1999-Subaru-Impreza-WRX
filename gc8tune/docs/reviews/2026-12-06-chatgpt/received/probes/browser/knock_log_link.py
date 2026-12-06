import asyncio, subprocess, tempfile, os, sys
from playwright.async_api import async_playwright
async def main():
 with tempfile.TemporaryDirectory() as data:
  proc = subprocess.Popen([sys.argv[1] if len(sys.argv)>1 else './gc8tune','-data',data,'-logs',data,'-token','fixture','-no-browser'],stdout=subprocess.PIPE,text=True)
  try:
   base = next(text.strip().split('/?')[0] for text in proc.stdout if 'http://127.0.0.1:' in text)
   async with async_playwright() as pw:
    b = await pw.chromium.launch(executable_path=os.environ.get('CHROMIUM', '/usr/bin/chromium'),args=['--no-sandbox'])
    p = await b.new_page()
    p.on("pageerror",lambda x: print("JS ERROR", x, flush=True))
    headers={'X-GC8-Token':'fixture','Origin':base}
    await p.goto(base+'/?t=fixture',wait_until='domcontentloaded')
    demo=await p.request.post(base+'/api/demo',headers=headers,data={})
    print("DEMO",demo.status,flush=True)
    logs=[]
    for signal in (0, -3):
     csv="Time (s),Engine Speed (rpm),Engine Load (g/rev),Knock correction (deg)\n" + "".join(f"{i*0.1:.1f},3200,1.8,{signal if i>5 else 0}\n" for i in range(20))
     r=await p.request.post(base+'/api/logs',headers={**headers, "X-Filename":"pull.csv"},data=csv.encode())
     st=await r.json()
     print('UPLOAD:',r.status, list(st),flush=True)
     assert r.status == 200
     logs.append(st['entry']['id'] if 'entry' in st else st['logs'][-1]['id'] if 'logs' in st else st['state']['logs'][-1]['id'])
    res=await p.request.post(base+'/api/autotune/run',headers=headers,data={'module':'knock','logs':[logs[-1]]})
    ev=(await res.json())['view']['proposal']['extra']['events']
    print("EVENTS",ev,"IDS",logs,flush=True)
    await p.goto(base+'/?t=fixture#auto/knock',wait_until='domcontentloaded')
    await p.get_by_role('button',name='Show in the log',exact=True).first.click()
    print("OPENED ",p.url.split('#')[-1],"EXPECTED LOG ID",logs[-1],flush=True)
    assert p.url.split('#')[-1]==f'logs/{logs[-1]}', 'event opens a different log than the analysis used'
    await b.close()
  finally:
   proc.terminate()
   proc.wait(timeout=10)
asyncio.run(main())
