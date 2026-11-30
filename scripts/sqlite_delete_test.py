import os, sqlite3, shutil, tempfile
SECRET = "SECRET-MESSAGE-42-my-private-chat"
d = tempfile.mkdtemp()
db = os.path.join(d, "momolite.db")
c = sqlite3.connect(db)
c.executescript("""
CREATE TABLE conversations(id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, updated INTEGER NOT NULL);
CREATE TABLE messages(id INTEGER PRIMARY KEY AUTOINCREMENT, conv_id INTEGER NOT NULL, role TEXT NOT NULL, text TEXT NOT NULL, ts INTEGER NOT NULL);
CREATE TABLE reminders(id INTEGER PRIMARY KEY AUTOINCREMENT, text TEXT NOT NULL, at INTEGER NOT NULL, state TEXT NOT NULL DEFAULT 'pending');
""")
c.execute("INSERT INTO conversations(title,updated) VALUES('c',1)")
c.execute("INSERT INTO messages(conv_id,role,text,ts) VALUES(1,'user',?,1)", (SECRET,))
c.commit()
# same deletes the app does in clearAll()/deleteConversation()
c.execute("DELETE FROM messages"); c.execute("DELETE FROM conversations"); c.commit()
raw = open(db, "rb").read()
recoverable = SECRET.encode() in raw
print(f"rows after delete: {c.execute('SELECT count(*) FROM messages').fetchone()[0]}")
print(f"deleted text still present in the db file bytes: {recoverable}")
c.close()
shutil.rmtree(d, ignore_errors=True)
