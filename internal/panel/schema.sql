CREATE TABLE meta(k TEXT PRIMARY KEY,v TEXT NOT NULL);
CREATE TABLE users(
 name TEXT PRIMARY KEY,role TEXT NOT NULL,active INTEGER NOT NULL,revision INTEGER NOT NULL,
 sites TEXT NOT NULL,abilities TEXT NOT NULL,hash BLOB NOT NULL,totp BLOB NOT NULL,last_step INTEGER NOT NULL DEFAULT 0,
 recovery TEXT NOT NULL
);
CREATE TABLE sessions(
 hash TEXT PRIMARY KEY,id TEXT UNIQUE NOT NULL,actor TEXT NOT NULL REFERENCES users(name),
 created INTEGER NOT NULL,expires INTEGER NOT NULL,recent INTEGER NOT NULL,revision INTEGER NOT NULL
);
CREATE TABLE invites(
 hash TEXT PRIMARY KEY,actor TEXT NOT NULL UNIQUE,role TEXT NOT NULL,sites TEXT NOT NULL,abilities TEXT NOT NULL,
 expires INTEGER NOT NULL,purpose TEXT NOT NULL
);
CREATE TABLE servers(
 id TEXT PRIMARY KEY,config TEXT NOT NULL,secret BLOB NOT NULL,rev INTEGER NOT NULL
);
CREATE TABLE people(
 site TEXT REFERENCES servers(id),world TEXT,ref TEXT,summary TEXT NOT NULL,lastseen INTEGER NOT NULL,
 PRIMARY KEY(site,world,ref)
);
CREATE TABLE samples(
 site TEXT REFERENCES servers(id),world TEXT,at INTEGER,metrics TEXT NOT NULL,
 PRIMARY KEY(site,world,at)
);
CREATE TABLE events(
 seq INTEGER PRIMARY KEY,site TEXT REFERENCES servers(id),world TEXT NOT NULL,ref TEXT NOT NULL,event TEXT NOT NULL,at INTEGER NOT NULL
);
CREATE INDEX event_filter ON events(site,world,ref,at);
CREATE TABLE details(
 site TEXT REFERENCES servers(id),world TEXT,ref TEXT,kind TEXT,content BLOB,sample INTEGER NOT NULL,
 PRIMARY KEY(site,world,ref,kind)
);
CREATE TABLE audit(
 seq INTEGER PRIMARY KEY,at INTEGER NOT NULL,actor TEXT NOT NULL,site TEXT NOT NULL,
 action TEXT NOT NULL,target TEXT NOT NULL,result TEXT NOT NULL
);
CREATE INDEX audit_time ON audit(at);
CREATE TABLE tokens(
 id TEXT PRIMARY KEY,hash TEXT NOT NULL UNIQUE,site TEXT NOT NULL REFERENCES servers(id),world TEXT NOT NULL,
 label TEXT NOT NULL,scopes TEXT NOT NULL,expires INTEGER NOT NULL,revoked INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE orders(
 id TEXT PRIMARY KEY,site TEXT NOT NULL REFERENCES servers(id),world TEXT NOT NULL,actor TEXT NOT NULL REFERENCES users(name),
 business TEXT NOT NULL,signature TEXT NOT NULL,revision INTEGER NOT NULL,account_rev INTEGER NOT NULL,
 payload TEXT NOT NULL,created INTEGER NOT NULL,expires INTEGER NOT NULL,state TEXT NOT NULL,
 fingerprint TEXT NOT NULL,session_id TEXT NOT NULL,confirmed INTEGER NOT NULL DEFAULT 0,
 UNIQUE(site,business)
);
CREATE INDEX order_query ON orders(site,world,created);
CREATE INDEX order_state ON orders(state,site);
CREATE TABLE lines(
 id TEXT PRIMARY KEY,order_id TEXT NOT NULL REFERENCES orders(id),pos INTEGER NOT NULL,
 ref TEXT NOT NULL,kind TEXT NOT NULL,subject TEXT NOT NULL,amount INTEGER NOT NULL,
 detail TEXT NOT NULL,state TEXT NOT NULL,reason TEXT NOT NULL,sent INTEGER NOT NULL DEFAULT 0,
 completed INTEGER NOT NULL DEFAULT 0,evidence TEXT NOT NULL DEFAULT '',UNIQUE(order_id,pos)
);
CREATE INDEX quota_lines ON lines(order_id,kind,ref,state);
CREATE TABLE library(
 site TEXT REFERENCES servers(id),world TEXT,kind TEXT,label TEXT,version INTEGER,
 data TEXT NOT NULL,enabled INTEGER NOT NULL,created INTEGER NOT NULL,
 PRIMARY KEY(site,world,kind,label,version)
);
CREATE TABLE plans(
 id TEXT PRIMARY KEY,site TEXT REFERENCES servers(id),world TEXT,actor TEXT REFERENCES users(name),
 revision INTEGER NOT NULL,user_rev INTEGER NOT NULL,settings TEXT NOT NULL,
 next INTEGER NOT NULL,enabled INTEGER NOT NULL,last TEXT NOT NULL DEFAULT ''
);
CREATE TABLE prefs(actor TEXT PRIMARY KEY REFERENCES users(name), favorites TEXT NOT NULL,recent TEXT NOT NULL);
PRAGMA user_version = 1;

