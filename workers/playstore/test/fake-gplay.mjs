// Pengganti google-play-scraper untuk test (OPINI_GPLAY_MODULE). Perilaku lewat env FAKE_GPLAY_MODE:
//   ok (bawaan) | 429 | parse | slow (halaman tanpa akhir, untuk uji cancel) | empty
const mode = process.env.FAKE_GPLAY_MODE || 'ok';
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

const apps = [
  { appId: 'id.contoh.satu', title: 'Contoh Satu', icon: 'https://play-lh.googleusercontent.com/ikon-satu', url: 'https://play.google.com/store/apps/details?id=id.contoh.satu', developer: 'Dev' },
  { appId: 'id.contoh.dua', title: 'Contoh Dua', icon: 'https://play-lh.googleusercontent.com/ikon-dua', url: 'https://play.google.com/store/apps/details?id=id.contoh.dua', developer: 'Dev' }
];

function review (app, i, date) {
  return {
    id: `${app.appId}-r${i}`,
    userName: `Pengguna ${i}`,
    userImage: 'https://play-lh.googleusercontent.com/a/avatar',
    date,
    score: (i % 5) + 1,
    url: `https://play.google.com/store/apps/details?id=${app.appId}&reviewId=${app.appId}-r${i}`,
    text: i % 2 ? `bpjs lemot 😭 ꦲꦏ꧀ꦱꦫ #${i}` : `aplikasi ok #${i}`,
    replyText: null,
    replyDate: null,
    version: '1.0',
    thumbsUp: i,
    criterias: []
  };
}

export default {
  sort: { NEWEST: 2, RATING: 3, HELPFULNESS: 1 },
  async search () {
    if (mode === '429') throw Object.assign(new Error('Error requesting Google Play:Response code 429 (Too Many Requests)'), { status: 429 });
    if (mode === 'empty') return [];
    return apps;
  },
  async reviews ({ appId, nextPaginationToken }) {
    if (mode === 'parse') throw new SyntaxError('Unexpected token < in JSON at position 0');
    const app = apps.find((a) => a.appId === appId);
    const page = nextPaginationToken ? Number(nextPaginationToken) : 0;
    if (mode === 'slow') await sleep(200);
    const base = Date.parse('2026-11-30T12:00:00Z') - page * 5 * 3600e3;
    const data = [];
    for (let k = 0; k < 5; k++) data.push(review(app, page * 5 + k, new Date(base - k * 3600e3).toISOString()));
    const more = mode === 'slow' ? true : page < 3;
    return { data, nextPaginationToken: more ? String(page + 1) : null };
  }
};
