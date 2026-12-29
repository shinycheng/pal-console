// Offline by default. Provide the three JSON files from the exact revision below.
import {readFileSync,writeFileSync} from 'node:fs'
import {join} from 'node:path'
import {createHash} from 'node:crypto'
const expected = {"items.json":"508316e91901f0c0d2281b1036b4f9bf0e2def6b","pal.json":"c2d5b31e155ac6ace636b031a2ca420863f3c12b","skill.json":"1c0848bb1db23719ad566adaef5b40f8bb929133"}
const dir=process.argv[2]
if(!dir) throw new Error('Pass path to PST web/src/assets @ f45a48ef25ce08a5311a27e55b17062ba0bb4362')
const input=['items.json','pal.json','skill.json'].map(file=>{
 const buf=readFileSync(join(dir,file))
 if(createHash('sha1').update("blob "+buf.length+"\0").update(buf).digest('hex')!==expected[file])throw new Error('Wrong source revision for '+file)
 return JSON.parse(buf)
})
function catalog(items,pals,skills){
 const out=[],names=new Map(items.en.map(i=>[i.key,i.name]))
 const valid=(id,name)=>/^[A-Za-z0-9_-]{1,95}$/.test(id)&&/\p{Script=Han}/u.test(name)&&!/(?:test|dummy|debug|obsolete|unused|bossdefeatreward|notuse|bossrush|_npc|admin)/i.test(id)&&!/(测试|已废弃|未使用|暂定|不可使用|未实装|占位)/.test(name)
 const alias={Money:"钱 金币 金钱 gold 金币袋",Sword:"铁剑 长剑 刀剑",Stone:"石块 石料",Wood:"木头 原木",CopperOre:"铁矿石 铜矿",CopperIngot:"铁锭 铜锭",PalSphere:"精灵球 捕捉球",ExplosiveBullet:"RPG 火箭筒弹药",SheepBall:"羊 绵悠悠",PinkCat:"猫",Penguin:"企鹅"}
 const group=(id,name)=>{
  if(/^PalEgg_/.test(id))return "帕鲁蛋"
  if(/Blueprint|设计图/i.test(id+name))return "设计图"
  if(/Bullet|Arrow|弹药|火箭弹|子弹|弹匣|弩箭/i.test(id+name))return "弹药"
  if(/rifle|Sword|Launcher|Assault|Bow|Grenade|Shotgun|Handgun|弓$|棒$|弩$|炮$|枪$|剑$|矛$|刀$|发射器/i.test(id+name))return "武器"
  if(/Armor|Helmet|Accessory|Shield|Glider|吊坠|戒指|头盔|护甲|衣服|背包|盔甲|发饰/i.test(id+name))return "装备"
  if(/Skill|技能|词条|技术书|科技书/i.test(id+name))return "技能"
  if(/meat|bread|medicine|fruit|食|肉|烤|煮|蛋糕|水果|野莓|牛奶|药品|饲料|沙拉|汤$|果汁|料理|汉堡|披萨|小麦|美味|面包|可乐/i.test(id+name))return "补给"
  if(/Axe_|Pickaxe|FishRod|钓竿|斧$|镐$|火把|抓钩/i.test(id+name))return "工具"
  if(/PalSphere|帕鲁球|捕捉球/i.test(id+name))return "帕鲁球"
  if(/Money|金币|货币|代币|勋章/i.test(id+name))return "货币"
  return "材料与其他"
 }
 const seen=new Set()
 function add(type,id,name,category,en){if(!valid(id,name)||seen.has(type+":"+id.toLowerCase()))return;seen.add(type+":"+id.toLowerCase());out.push({type,id,name,category,alias:((alias[id]||"")+" "+(en||"")).trim()})}
 for(const {key,name} of items.zh) add(/^PalEgg_/.test(key)?"egg":"item",key,name,group(key,name),names.get(key))
 for(const [i,[id,name]] of Object.entries(pals.zh).entries()){
  if(i>=733||/^(BOSS|GYM|RAID|PREDATOR|SUMMON|Yakushima|Quest|POLICE|test)|(_Oilrig|_Tower|_Quest|_Invader|_Avatar|_BossRush)/i.test(id))continue
  add("pal",id,name,"帕鲁",pals.en[id])
 }
 for(const [id,obj] of Object.entries(skills.zh)) add("trait",id,obj.name,"被动技能",skills.en[id]?.name)
 const top=["Money","Sword","PalSphere","Stone","Wood","CopperIngot","ExplosiveBullet","PalSphere_Legend","Cake","Anubis","SheepBall","PinkCat","JetDragon","Penguin","PalEgg_Fire_01"]
 const score=i=>top.includes(i.id)?top.indexOf(i.id):100
 return out.sort((a,b)=>score(a)-score(b))
}
const out=catalog(...input)
writeFileSync(new URL('../internal/catalog/data.json',import.meta.url),'[\n'+out.map(o=>JSON.stringify(o)).join(',\n')+'\n]\n')
