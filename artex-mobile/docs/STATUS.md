# الحالة: اتنفذ واتجرب ↔ لسه خطة

آخر تحديث: 30 نوفمبر 2026 (10 صباحاً).

## اتنفذ واتجرب فعلاً

| البند | الدليل |
| --- | --- |
| schema + دوال ريمو على مشروع Supabase حقيقي | الميجريشنز 0001/0002/0003 اتنفذت من SQL Editor ورجعت "Success. No rows returned"؛ `GET /rest/v1/tasks` رجع 200 `[]` |
| claim_task بيسجل العامل | `POST /rest/v1/rpc/claim_task` رجع `[]` على طابور فاضي، وبعدها ظهر صف `agents` باسم "ريمو" |
| تنفيذ مهمة كاملة من غير تدخل | مهمة `72ba4901-afd8-4274-838a-293ec9bd693f`: الحالة `succeeded`، `attempts=1`، `result={"steps":3,"duration_s":4}`، والأحداث من "بدأ التنفيذ" لحد "خلصت" مع checkpoint بعد كل خطوة |
| الاستكمال بعد انقطاع | مهمة `84af4528-90a2-4009-8808-92d9cf961e97`: حطينا checkpoint للخطوة 2 (زي ما Codespaces وقف)، ريميو بدأ بـ "استكمال من الخطوة 3 من 4" ونفّذ 3 و4 بس وخلص `succeeded` |
| اختبارات Go | `go test ./...` — agent + runner + store كلهم PASS. runner بيشغّل أوامر shell حقيقية، ويتحقق من كود الخروج، ومن إن المهلة بتقتل العملية (sleep 5 بمهلة 1 ثانية) |
| واجهة الويب تبني وتتحقق | `npx vitest run` = 10 اختبارات PASS على منطق الواجهة، و`npm run build` نجح (tsc --noEmit + vite build) |

| دورة كاملة من مسار الواجهة نفسها (anon key + RLS) | `web/scripts/e2e-check.mjs`: مستخدم A عمل مشروع ومهمة بـ anon key، ريميو نفّذها → `succeeded` + `result={"steps":1,"duration_s":1}` + 5 أحداث (بدأ التنفيذ/خطوة/stdout/checkpoint/خلصت) |
| عزل المستخدمين (RLS) | نفس الاختبار: مستخدم B شاف 0 مشاريع و0 مهام من بيانات A |
| إصلاح لقي من الاختبار الحقيقي | `0004_fix_projects_select.sql`: إدراج مشروع بـ RETURNING كان بيفشل بسبب سياسة SELECT قبل ما ترigger الملكية يشتغل — اتصلح واتنفذ على المشروع واتأكد بإعادة الاختبار |

## مكتوب بس لسه مش متجرب في متصفح حقيقي

- تسجيل الدخول/إنشاء حساب من شاشة Auth نفسها (الكود موجود ومسار signInWithPassword اتجرب من سكربت، لكن مش من الشاشة في متصفح).
- قراءة الأحداث realtime في الواجهة (الاشتراك مكتوب، مش متجرب في متصفح).
- شاشة الذاكرة.
- PWA offline (service worker) — الملف موجود، مش متجرب على موبايل.

## لسه خطة (مش مكتوب أصلاً)

- ربط ARTEX Core نفسه بـ Supabase (المحرك لسه بيشتغل بمنظومته القديمة).
- تحويل هدف حر إلى خطوات (planner) من الواجهة.
- توسيع MCP وعرض الأدوات في الواجهة.
- رفع المخرجات كـ artifacts (الجدول جاهز، رفع الملفات لأ).

## اتكتب واتجرب محلياً + اتطبق على Supabase الحقيقي (29 نوفمبر)

| البند | الدليل |
| --- | --- |
| إصلاحات أمنية (docs/SECURITY-REVIEW.md) | go vet + gofmt + `go test -race` + vitest (15) + build؛ CI أخضر على 6f5e751 (run 46286574209) و2f0020f (run 46286798767) |
| ميجريشنز 0005 و0006 و0007 و0008 | اتنفذت من SQL Editor؛ query على الـ catalog أكد الجداول والدوال والسياسات، وإن anon معاه صفر صلاحيات على الجداول |
| شاشة المحادثة + ذاكرة + عامل chat في ريمو | كود واختبارات وحدة (Go + vitest). **غير مؤكد** على بيانات حقيقية |
| خزنة الموصلات + موافقة لمرة واحدة | كود واختبارات وحدة. **غير مؤكد** end-to-end |
| GitHub Actions | `artex-mobile.yml` شغال. `artex-mobile-pages.yml` بيشتغل على main أو يدوي فقط، وتفعيل Pages **غير مؤكد** |

## غير مؤكد / ناقص

- `web/scripts/e2e-check.mjs` قديم: مش متحدّث للـ allowlist والمحادثة.
- تشغيل ريمو محتاج: `REMO_ALLOWED_USERS` (معرّف مستخدمك في Supabase)، و`LLM_BASE_URL` و`LLM_API_KEY` و`LLM_MODEL` للمحادثة، و`CONNECTOR_*` لكل موصل.
- أي اختبار على موبايل.
- ربط ARTEX Core الكامل (Phase 3c).

## اختبار وظيفي على Supabase الحقيقي (29 نوفمبر، 7:15 م) — اتأكد
`supabase/tests/e2e_rls.sql` اتشغّل في SQL Editor على المشروع الحقيقي بمحاكاة JWT لكل دور (authenticated/service_role/anon)، وبينتهي بـ exception عشان كل حاجة تتعمل rollback. النتيجة:
`user_msg_insert=ok; assistant_insert_blocked=ok; user_claim_blocked=ok; user_msg_update_blocked=ok; claim_chat=true/working; second_claim_rows=0; ctx_msgs=2 mem=1; final_status=done; bad_secret_ref_blocked=ok; status_pending=pending; consume_unapproved=null; other_user_approve_rows=0; owner_approve_rows=1; owner_set_used_blocked=ok; owner_edit_action_blocked=ok; consume1=CONNECTOR_GH; consume2=null; consume_denied=null; audit_rows=6; anon_tasks_blocked=ok`
يعني: المحادثة (claim/streaming/ذاكرة/finish) وخزنة الموصلات (موافقة لمرة واحدة، رفض، عزل بين المستخدمين، سجل تدقيق) والصلاحيات شغالة على الداتا الحقيقية.
**غير مؤكد لسه**: طبقة HTTP بتاعة ريمو مع مفاتيح sb_secret الجديدة، ومحادثة حقيقية بموديل Qwen (مستني المفتاح).

## الشات كشاشة رئيسية (29 نوفمبر، 7:35 م)
بطلب من Mohamed: الموقع بيفتح على شات زي ChatGPT (خانة تحت + زر إرسال، قايمة محادثات سابقة، المهام والذاكرة والخزنة في القايمة).
المرفقات: صور (بتتصغّر في المتصفح ≤1280px وبتتحفظ مع الرسالة، ميجريشن 0009 اتطبقت)، وملفات نص/كود ≤100KB بتتدمج في الرسالة. PDF/Word **مش مدعومين** لسه.
الصوت: إدخال بـ Web Speech API (ar-EG) وقراءة الردود بـ speechSynthesis. **غير مؤكد** على موبايلك لحد ما تتجرب (بيعتمد على المتصفح).
الرؤية: ريمو بيبعت الصور للنموذج بس لما LLM_VISION=1 (لازم موديل رؤية)، غير كده بيبلّغ إن الموديل مش بيدعم الصور. اتجربت لايف (2026-11-30 12:30): صورة فيها دايرة حمرا ومربع أزرق ونص ARTEX 42 اتوصفت صح. السبب: الـ API المتوافق مع OpenAI عند Cloudflare بيرفض أجزاء الصور لموديل llama-3.2-vision، فريمو بيستخدم endpoint الأصلي `/ai/run` (prompt + base64) لطلبات الصور.

## تحقق end-to-end من الواجهة الحقيقية (30 نوفمبر 2026)

| البند | الدليل |
| --- | --- |
| محادثة حقيقية | سؤال من الموقع → رد موديل من Cloudflare Workers AI عبر ريميو في Codespace (llama-3.3-70b-instruct-fp8-fast) |
| مهمة كاملة | 3 خطوات (echo/date/go version) → succeeded + 3 checkpoints + stdout ظاهر |
| الخزنة | connector على CONNECTOR_TEST بقيمة وهمية: طلب موافقة بنص الأمر → موافقة واحدة → "connector ok" → succeeded، والسر ما ظهرش في السجل |
| أسرار Codespaces | LLM_BASE_URL / LLM_MODEL / LLM_API_KEY / SUPABASE_URL / SUPABASE_SERVICE_ROLE_KEY / REMO_ALLOWED_USERS |
| ملاحظة | ريميو بيقف لما الـ Codespace ينام (30 دقيقة خمول) وبيكمل من checkpoint — مش 24/7 |
| تشغيل تلقائي | `.devcontainer` في جذر الريبو بيشغّل `artex-mobile/scripts/start-remo-bg.sh` عند بدء الـ Codespace (لوج: `~/remo.log`). المستخدمين المسموح لهم متحطين افتراضياً في `codespaces-boot.sh` (id مش سر) ومتضافين لقيمة `REMO_ALLOWED_USERS` |
| غير مؤكد | موبايل؛ Phase 3c؛ تشغيل ريمو تلقائياً بعد إعادة البناء (راجع آخر تقرير) |
