#!/usr/bin/env python3
"""Disposable integration test inside a PRIVATE lab network. Never accepts a production server as input.
Read one-time panel bootstrap from stdin. No file persistence of authentication or server material.
"""
import base64
import hashlib
import hmac
import http.client
import ipaddress
import json
import secrets
import struct
import sys
import time

host = ipaddress.ip_address(sys.argv[1])
if not host.is_private:
    raise SystemExit("Private acceptance network required")
port = 8080
origin = 'http://contract.invalid:8080'
cookie = csrf = ''
pwd = secrets.token_hex(20)
credentials = dict(game='training-game', read='training-read', grant='training-grant', mod='training-mod')
fixture = "http://pc-contract-server:19000"

def request(path, body=None, expected=200):
    global cookie, csrf
    conn = http.client.HTTPConnection(str(host),port,timeout=25)
    headers = {'Host':'contract.invalid:8080','Origin':origin,'Content-Type':'application/json',
        'X-CSRF-Token':csrf,'Cookie':cookie}
    conn.request('POST' if body is not None else 'GET', '/app/'+path, json.dumps(body) if body is not None else None, headers)
    res=conn.getresponse()
    if res.getheader('Set-Cookie'): cookie=res.getheader('Set-Cookie').split(';',1)[0]
    content=res.read()
    conn.close()
    if res.status != expected: raise RuntimeError((path.split('/')[0],res.status,expected))
    if any(secret.encode() in content for secret in [*credentials.values(),pwd,'192.0.2.33','steam_76561198']):
        raise RuntimeError("unexpected sensitive field in response")
    obj=json.loads(content)
    if path=='bootstrap' and 'session' in obj:csrf=obj['session']['csrf']
    return obj

began = time.monotonic()
boot = request('bootstrap')
assert boot['initialized'] is False and boot['simulationOnly'] is False
c = request("setup",dict(name="integration",password=pwd,invite=sys.stdin.readline().strip()))
msg=struct.pack('>Q',int(time.time())//30)
d=hmac.new(base64.b32decode(c['secret']), msg, hashlib.sha1).digest()
code='%06d'%((struct.unpack_from('>I',d,d[-1]&15)[0]&0x7fffffff)%1000000)
request('setup/finish',dict(challenge=c['challenge'],code=code))
request('bootstrap')
meta=request('servers')
proof=dict(password=pwd)
def create(label,game='',plugin='',origin='http://training.invalid',private=True,grants=False):
    server=dict(name=label,game=game,plugin=plugin,origin=origin,private=private,
        scopes=[],limits=meta['limits'])
    return request('servers',dict(server=server,credentials=credentials,proof=proof,auto=grants))
def check(server):
    return request('servers/'+server['id']+'/test',{})['snapshot']

s=create("fixture",fixture+'/v1/api/',fixture,'http://training.invalid',True,True)
assert not s['demo'] and not s['world'] and s['game'].endswith('/v1/api')
assert len(s['scopes'])==24 and 'config' not in s['scopes'] and 'rcon' not in s['scopes']
snap=check(s)
assert all(v=='ok' for v in snap['codes'].values()),snap['codes']
players=[p for p in snap['players'] if p['ready']]
assert len(players)==5 and players[0]['name']==players[1]['name']
assert snap['world'] == "782f80a9c82c427e9de5752dae173beb"
ref=players[1]['ref']
s=request("servers/"+s['id']+"/bind",dict(proof=proof,revision=s['revision'],ref=ref,world=snap['world']))
assert s['paired'] and s['world']==snap['world']
print("real TCP adapters, Basic/Bearer/Origin, world pairing, dual identity OK")
for label,game,plugin,source,private,want in [
    ('game-only',fixture,'','',True,('ok','disabled')),
    ('pd-only','',fixture,'http://training.invalid',True,('disabled','ok')),
    ('wrong-origin',fixture,fixture,'http://not-allowed.invalid',True,('ok','origin')),
    ('wrong-path',fixture+'/wrong',fixture,'http://training.invalid',True,('missing','ok')),
    ('no-private',fixture,fixture,'http://training.invalid',False,('address','address')),
]:
    checked=check(create(label,game,plugin,source,private))
    assert (checked['codes']['info'],checked['codes']['version'])==want,(label,checked['codes'])
    print(label,'OK')
catalog=meta['catalog']
def send(line,refs,private=None):
    business=secrets.token_hex(16)
    o=request('grants/preview',dict(refs=refs,site=s['id'],world=s['world'],catalog=catalog,business=business,lines=[line],private=private))
    path='grants/'+o['id']
    params=dict(site=s['id'],world=s['world'],fingerprint=o['fingerprint'],proof=proof,business=business,acknowledge=True,confirmSite=o["payload"]["siteName"])
    for _ in range(2): assert request(path+'/confirm',params)['id']==o['id']
    for _ in range(70):
        data=request(path)
        if data['state']=='closed':break
        time.sleep(.15)
    assert data['result']=='ok' and len(data['receipts'])==1, (line['kind'],data['result'])
    print('single confirmed receipt',line['kind'])
tmpl=dict(kind="template",label='event_lab_v1.json',enabled=True,draft=dict(PalID='Anubis',Gender='None',Level=11,PartnerSkillLevel=1,Passives=[]))
request('servers/'+s['id']+'/library',dict(resource=tmpl,world=s['world'],revision=s['revision'],installed=True,proof=proof))
def details(kind):
    return request('servers/'+s['id']+'/players/'+ref+'/'+kind+'?fresh=1')['data']
before=details('progression')['values']
for line in [
 dict(kind='item',id='Money',amount=25),dict(kind='pal',id='Anubis',amount=1,level=11),
 dict(kind='egg',id='PalEgg_Fire_01',species='Penguin',amount=1,level=12),
 dict(kind='template',file='event_lab_v1.json',amount=1),
 dict(kind='exp',amount=500),dict(kind='tech',amount=4),dict(kind='ancient',amount=1),
 dict(kind='announce',amount=1,text='Fixture only'),dict(kind='save',amount=1)
]:send(line,[] if line['kind'] in ('announce','save') else [ref])
assert next(a['count'] for a in details('items')['rows'] if a['id']=='Money')==375
pets=details("pals")["rows"]
assert len([p for p in pets if p["group"]=="队伍"])==2
assert any(p["group"]=="据点 1" and p["count"]==12 for p in pets)
after=details('progression')['values']
assert [after[k]-before[k] for k in ('经验','科技点','古代科技点')]==[500,4,1]
guilds=request('servers/'+s['id']+'/guilds')
assert guilds['calibrated'] and guilds['errorUnits']<5
send(dict(kind='kick',amount=1,text='exercise'),[players[2]['ref']])
send(dict(kind='ban',amount=1,text='exercise'),[players[3]['ref']])
blocks=request('servers/'+s['id']+'/bans')
assert len(blocks)==1
send(dict(kind='unban',amount=1,text='exercise'),[blocks[0]['ref']])
assert request('servers/'+s['id']+'/bans')==[]
print("inventory, progression +500/+4/+1, guild pairs, moderation readback OK")
# The second suite also needs independent step-up proofs. Respect the production
# limit of 20 password confirmations per minute, including setup and site edits.
print("Waiting for the next verification window without relaxing production limits")
time.sleep(max(0,65-(time.monotonic()-began)))
assert details('player')['rows']
assert details('techs')['rows']
assert request("servers/"+s['id']+"/guilds?ref="+guilds['list'][0]['ref'])['guild']['items']
send(dict(kind='relic',id='CapturePower',amount=2),[ref])
assert details('progression')['sections']['遗物点']['CapturePower']=='2'
for kind in ['learntech','forgettech']:
    send(dict(kind=kind,id='Technology_Test',amount=1),[ref])
    assert any(row['id']=='Technology_Test' for row in details('techs')['rows'])==(kind=='learntech')
for kind,key in [('summonPal','Anubis'),('summonNPC','TestNPC')]:
    send(dict(kind=kind,id=key,level=20,amount=1,pos=dict(x=1,y=2,z=3)),[])
for kind in ['broadcast','alert']:
    send(dict(kind=kind,text='Simulation notice',amount=1),[])
send(dict(kind="message",id="PlayerChat",text="Simulation message",amount=1),[ref])
for kind in ['banip','unbanip']:
    send(dict(kind=kind,amount=1,text='Simulation only'),[],dict(address='203.0.113.17'))
    rows=request('servers/'+s['id']+'/ban-history',dict(world=s['world'],filters={}))
    assert len(rows)==int(kind=='banip') and '203.0.113.17' not in json.dumps(rows)
first=guilds['list'][0]['guild']
send(dict(kind='deletebase',id=first['camps'][0]['id'],text=first['name'],amount=1),[])
assert len(request("servers/"+s["id"]+"/guilds")["list"][0]['guild']['camps'])==4
send(dict(kind='reload',amount=1),[])
print('Extended simulated operations OK, including readbacks and duplicate confirmation checks')
