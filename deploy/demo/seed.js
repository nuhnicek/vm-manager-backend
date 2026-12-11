// Demo accounts (mongosh script). Passwords are stored in the legacy SHA-256 format on purpose:
// the server upgrades them to bcrypt on first login, which exercises that path too.
const crypto = require('crypto');
const sha = (s) => crypto.createHash('sha256').update(s).digest('hex');
const db2 = db.getSiblingDB('lab411');
const users = [
  { uuid: '7a1d0c2e-1111-4a5b-9c01-0000000000aa', email: 'ucitel@skola.cz', role: 'teacher', pw: 'Ucitel123!' },
  { uuid: '7a1d0c2e-1111-4a5b-9c01-000000000001', email: 'jan.novak@skola.cz', role: 'student', pw: 'Student123!' },
  { uuid: '7a1d0c2e-1111-4a5b-9c01-000000000002', email: 'eva.mala@skola.cz', role: 'student', pw: 'Student123!' },
  { uuid: '7a1d0c2e-1111-4a5b-9c01-000000000003', email: 'petr.dvorak@skola.cz', role: 'student', pw: 'Student123!' },
];
for (const u of users) {
  db2.users.updateOne({ uuid: u.uuid }, { $setOnInsert: { uuid: u.uuid, email: u.email, role: u.role, password: sha(u.pw) } }, { upsert: true });
}
db2.classes.updateOne(
  { id: 'demo-class-it3a' },
  { $setOnInsert: {
    id: 'demo-class-it3a', name: 'IT3A – Počítačové sítě', created_by: users[0].uuid, created_at: new Date(),
    student_uuids: [users[1].uuid, users[2].uuid],
  } },
  { upsert: true },
);
print('demo users ready');
