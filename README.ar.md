# ARTEX

<div dir="rtl">

**اختبار اختراق آلي، وكل نتيجة معاها دليلها.**

الريبو ده نسخة مستقلة (import) من [BaaRai/ARTEX](https://github.com/BaaRai/ARTEX) — التفاصيل
في [UPSTREAM.md](UPSTREAM.md). التوثيق الإنجليزي الكامل: [README.md](README.md).

منصة اختبار اختراق self-hosted بيشغّلها LLM: المخطِّط بيقسّم الهدف لمهام، والـworkers بينفّذوا
بأدوات حقيقية، وكل نتيجة بتتكتب في **جرافين مترابطين**: واحد للي إنت عارفه عن الهدف، وواحد
لمسار الاختبار نفسه. كل finding بيقدر ياخد معاه الـrequest والـresponse اللي بيثبتوه.

## المميزات

- **بتستكشف، مش بتتكلم.** تفكيك الهدف ← إرسال المهام ← تنفيذ ← كتابة النتيجة، حلقة مقفولة
  لحد ما الهدف يثبت.
- **جرافين وأثر تدقيق واحد.** جراف الأصول المشترك بيقول *إيه الموجود*، وجراف الاستكشاف لكل
  مهمة بيقول *إيه اللي اتجرّب وطلع إيه وليه*.
- **نتائج بدليل.** MITM proxy بيسجّل + إضافة متصفح بيلتقطوا الترافيك الحقيقي، والـfindings
  والاقتباسات وإعادة الاختبار مربوطة بالـrequest/response بالظبط.
- **استقلالية بفرامل.** موافقات بشرية، قواعد argv-prefix، بوابات scope/deny، حدود توكنات
  ودورات، حاكم ضوضاء للهدف، وتأطير لحقن الـprompt في مخرجات الأدوات.
- **self-hosted ومش مربوط بموديل واحد.** بايناري Go واحد والواجهة Next.js مدمجة، PostgreSQL،
  وأي endpoint متوافق مع Anthropic/OpenAI، أو Ollama محلي.

## المتطلبات

- Go 1.22+ وNode 20+ (لبناء الواجهة)
- Docker + Docker Compose (أسهل طريق)
- PostgreSQL (بييجي في الـcompose)
- مفتاح موديل واحد على الأقل (أو Ollama محلي)

## التشغيل السريع

```bash
git clone https://github.com/Mohamed2820/ARTEX-Mobile.git
cd ARTEX-Mobile
cp .env.example .env          # حط POSTGRES_PASSWORD
docker compose up -d --build
docker compose logs artex | grep "Setup token"
```

افتح `http://localhost:8787`، وأول زيارة لـ`/setup` بتطلب توكن الإعداد اللي طلع في اللوج.

## البناء من المصدر

```bash
./build.sh                    # بايناري واحد + الواجهة المدمجة
./build.sh --release          # كل الأهداف المدعومة + أرشيفات
./start.sh                    # تشغيل مع إعادة تشغيل تلقائي لو الكود خرج بخطأ
```

## الاختبارات

```bash
go test ./...                                  # Go
cd web && npm ci && npm run check && npm test  # الواجهة
```

## هيكل المشروع

| المسار | إيه فيه |
|---|---|
| `cmd/artex/` | نقطة الدخول للبايناري |
| `server/` | الـHTTP API، الجلسات، الإعدادات، التدفق |
| `agent/` | المخطِّط والـworkers وحلقة التنفيذ |
| `db/` | الوصول لقاعدة البيانات والترحيلات |
| `intercept/`, `traffic/`, `egress/` | الـproxy والتقاط الترافيك وقواعد الخروج |
| `guard/` | بوابات النطاق والموافقات والحدود |
| `evidence/`, `report/`, `archivestore/` | الأدلة والتقارير والأرشيف |
| `llmpool/`, `llmrec/`, `sidequestion/` | إدارة المزوّدين وتسجيل الاستخدام |
| `notify/` | إشعارات مع إخفاء الأسرار |
| `web/` | واجهة Next.js |
| `docs/` | المعمارية والتشغيل والحوكمة وقواعد الـtraffic |

## الأمان

- **الترخيص AGPL-3.0 كما هو من الأصل.** الكود الأساسي ملك مؤلفي ARTEX الأصليين؛ تعديلات
  محمد هشام تحت نفس الترخيص. مفيش سطر حقوق مضاف لملفات الأصل — الحقوق محفوظة لأصحابها
  وموثّقة في [UPSTREAM.md](UPSTREAM.md) و[LICENSE](LICENSE).
- **مفيش أسرار في الريبو.** `.env.decoy` و`config/backup/*.decoy` ملفات طُعم بمفاتيح مزيفة من
  canarytokens.org، وأي حد يستخدمها بيوصل إنذار بالـIP والوقت.
- **`.env` بقى متجاهَل في git** (كان ناقص، والـquick start بيقولك تعمله وتحط فيه كلمة سر
  قاعدة البيانات).
- **فحص أسرار تلقائي** بـgitleaks على كل push، وDependabot بيتابع Go وnpm والـactions وDocker.
- **2FA على حساب جيت هاب لازم يفضل شغال.**
- **بلّغ عن ثغرة** من تبويب Security ← Report a vulnerability ([SECURITY.md](SECURITY.md)).

</div>
