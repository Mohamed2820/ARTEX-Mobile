# ARTEX-Mobile

واجهة تحكم ويب (PWA) + وكيل تنفيذ بعيد اسمه **ريمو**، فوق محرك ARTEX الأصلي.

- **الهاتف/المتصفح** هو مركز التحكم: محادثة، مهام، حالة التنفيذ، وذاكرة المشروع.
- **ARTEX Core** (الكود الأصلي في هذا المستودع) يفضل هو المحرك، ومفيش أي وظيفة أصلية بتتحذف.
- **ريميو (Remo)** وكيل Go بياخد المهام من Supabase، ينفذها في Linux (GitHub Codespaces)، يبعت المخرجات أول بأول، ويحفظ نقطة استكمال بعد كل خطوة — فلو Codespaces وقف، المهمة تكمل من آخر نقطة.
- **Supabase** هو الذاكرة وحالة المهام والنتائج.

## الهيكل

```
artex-mobile/
  supabase/migrations/   0001 schema · 0002 دوال ريمو · 0003 الصلاحيات والملكية
  remo/                  وكيل التنفيذ (Go) + اختبارات
  web/                   واجهة التحكم (React + Vite + PWA)
  scripts/               تشغيل ريمو في Codespaces
  docs/                  SPEC / ARCHITECTURE / STATUS
```

## التشغيل السريع

### 1) قاعدة البيانات

افتح Supabase → SQL Editor ونفّذ الملفات بالترتيب:

```
supabase/migrations/0001_init.sql
supabase/migrations/0002_rpc.sql
supabase/migrations/0003_grants_and_owner.sql
```

### 2) واجهة التحكم

```bash
cd artex-mobile/web
cp .env.example .env        # حط VITE_SUPABASE_URL و VITE_SUPABASE_ANON_KEY
npm install
npm run dev                 # http://localhost:5173
npm run build               # نسخة الإنتاج + PWA
```

### 3) ريمو

```bash
cd artex-mobile/remo
SUPABASE_URL=https://<ref>.supabase.co \
SUPABASE_SERVICE_ROLE_KEY=<service_role> \
REMO_RUNNERS=cloud \
go run ./cmd/remo
```

في Codespaces: `bash artex-mobile/scripts/codespaces-boot.sh` (بيقرا المفاتيح من Codespaces secrets).

## الأمان

- مفتاح `service_role` **مش** بيدخل المتصفح ولا الكوميت. بيتحط في Codespaces secrets أو في بيئة السيرفر.
- كل الدوال اللي بتحرك المهام (`claim_task`, `complete_task`, …) `SECURITY DEFINER` ومتاحة لـ `service_role` بس.
- RLS شغال على كل الجداول: المستخدم بيشوف مشاريعه هو بس.
- المستخدم بيعمل المهمة، وريميو بس هو اللي بيغيّر حالتها.

## الحالة

شوف `docs/STATUS.md` — فيه فصل واضح بين اللي **اتنفذ واتجرب فعلاً** واللي **لسه خطة**.
