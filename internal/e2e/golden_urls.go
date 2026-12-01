package e2e

// goldenURLs: URL asli yang BENAR untuk setiap item collector fixture, ditulis tetap (golden) dari isi
// testdata — BUKAN keluaran parser saat runtime (review M1 r2 P/K-06). Sumber tiap baris:
//   - gdelt: field "url" testdata/gdelt/artlist_sample.json (apa adanya, termasuk ?utm_source);
//   - gnews: <link> testdata/gnews/banjir_jakarta.xml (redirect Google News; boleh diganti worker
//     linkresolve dengan URL artikel asli — Unresolved);
//   - ytdlp: https://www.youtube.com/watch?v=<id> dari "entries[].id" testdata/youtube/ytsearch20_banjir_jakarta.json;
//   - portal: post uji XSS + href artikel di testdata/portal/*.html (dua kartu pertama per situs dalam 7 hari;
//     sindonews hanya satu). Republika menulis href "berita//<id>" (garis miring ganda) — URL benarnya
//     satu garis miring.
//
// Regresi parser (mis. ?v= hilang, path artikel terbuang → halaman indeks) membuat href kartu tidak
// ada di daftar ini, sehingga E2E gagal walau href = keluaran parser.
var goldenURLs = []goldenURL{
	{Collector: "gdelt", URL: "https://contoh-berita0.id/news/2026/11/30/banjir-jakarta-0?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita1.id/news/2026/11/29/banjir-jakarta-1?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita2.id/news/2026/11/28/banjir-jakarta-2?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita0.id/news/2026/11/27/banjir-jakarta-3?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita1.id/news/2026/11/26/banjir-jakarta-4?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita2.id/news/2026/11/25/banjir-jakarta-5?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita0.id/news/2026/11/24/banjir-jakarta-6?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita1.id/news/2026/11/23/banjir-jakarta-7?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita2.id/news/2026/11/22/banjir-jakarta-8?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita0.id/news/2026/11/21/banjir-jakarta-9?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita1.id/news/2026/11/20/banjir-jakarta-10?utm_source=gdelt"},
	{Collector: "gdelt", URL: "https://contoh-berita2.id/news/2026/11/19/banjir-jakarta-11?utm_source=gdelt"},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMivAFBVV95cUxPZnNCb0xhTi03OG5lNllnZXJadGNLcll2LUhiYzZEMUNFeWY4UkhWeHN5S3BndmxiY3ZvY0VfQjRJekQxU2FQcG5EeVFXRDNpUmlmMl9nVTJuU3NpRVVJSmh6VzlkOFJGNWowQnRHRmxYNnFieTZpU1k3UlBKVEhpY09TTFJBclowTEYtcmJYbXZIczI3S1ZkaXlHLW52OXhaQXZOQ0lIalBHMXhWUGI3SWFHLXZyTEtOakNkMQ?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiugFBVV95cUxQM2lKcU00NDYydnA2RVM2ZWVJN05yMS1GcWxBQmxOS1NSUjVfRE1JdWJDQllIQ3h1RnNBRmRjcUFvY0ZJR1pYeGtBR0lkNWpId1d5UW1SeVhtbTVkbUNRWWNHWEtScjhxZHpfMDZkbER5LTRlQlJpcU9EaWhHeUhNMTRTelgzY1czanRTamp1WHE3ZjUyb0lZSVdFcWt1SnBSX2F0bGFnS2llNVV6MlJHZ25iTEtXQ3NCa0E?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMisgFBVV95cUxOU0lxMUZLbE9mYzV3WElWSHB1SzRxMnRmS3RaUGxuVTVnZzNucVNIc2NNeXF0dTdGTm5FbE15N1VfX2YwVGhvNFZ1ZERCbU9JZ2tUV1BDNWtUWGlnNk8tZmFNOGpHSGVBU3lKaDN5RXJCZXo2VWwwQ3J4VC1wX0JxVFZiMnB6ZjVZdXpqeUcxaTFJVjVDNWNfMG91Q09WTmpwUGtVMzZ2bjhxMUk5bTF0QzFR?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMisgFBVV95cUxPQ1lIYmlBcFRXSmN2ZmxwQnN4VEt1NE44VHBFT1VvOFBOc2pxT2RBdWhTbG0wbzNwbV9aVUxiNVFRaFhHY3k1VlBEaW5abVNWUmI2dU1zN2hmanpoODVLbW5Mc0ZRSG5nU3psSXNCRDJEMGRhdHBBY0U1NjJZYW9Rd0lDaDVLQzRDcDhlNmdpenVGdnFkWXFUT3Z2QWQyUVNFUjN1Um5tNjJGNkRpdGMwUE9R0gG3AUFVX3lxTE5wZjhqcnc3bmh2UGVxeTJ3TFJsMEp1SGszNURFTThjNC1ZLWIwQ0t5RWl3bUhobG5ZcE5tWHptTElpOVd3Mi02by1SRUQxaTZIVVRacWNScUdrT093Q2RFSDdBbGF6Y3lELWRpN1BuWGJtdHBkQjZIQ3ktS2xHZFVKSTRZX2dZVDB0emQ5WVZfQjdZUW40MHlEMk9LNERmR3ZLZl9RaTBGN3J4NVFjTXQ0UHI4dWJyQQ?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiywFBVV95cUxOOVAzWUdNNXU1b3M5R2lkVVdCYWNTaE9nZDI2cE1LWGdPNVI1WjJmaWw5SVBQNjc3b3NsMFJ1ZnozM0d4OHk3cGM3MlN2TXlXeW56WThadjZzUVVjU0dSZVNkOVozWXBMZ3VwTlc2dF90S2JMcjBRbU1aSTU4Y2Eydnc3c19rOE9rNjlFemhWOWxYc00tQlk5R3BnSmFxdFp4ME1vSy1XRDFMWVRMbmx2WGtDck5YOHdraDRHZzZFcGNwTmJkSjdTaWhCQdIB0AFBVV95cUxPOEdrb0FFVVRaS0pjZ2VfYkd1NDluSTR5OU9YUnBGWTBiRGcwek13MENXMG1PdjFPcXZqSHBFbmVmd0VUWDNlWFpqUFJWOTluTW1seHRmYjVjR19sS3RlbHhmU1lCZHJuRkkxX0Y0N3JKMU96RlRBVHJMcURzRHlqNjBPVVdPb2FkU0w5Ml9SQ1p1Qm1uZjFVbUJHOHRJSjFQVksyZ3Z1dkotZ0lBaDE3dHRZUFh5aTJ2WHdwTnRwNXlkWERJalFEVmZveHlTMnh4?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiakFVX3lxTE9zRFJOMnA2V3VodS16dVpwMGFkSmc4czh2TXI3TGdPZTlhUVZvYUNCSnU5R0tpcDYzOVViVmJEdlR0dUhYRElMQmtyY05qTVRqXzd4MWkzM09jMGxNU2MxOFd2dVFvSjVuemc?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiiAFBVV95cUxOd2pGOFpjV2JqOEkxYW9lcWV3UktPTTA3dWdQNEhENEFaS0Y4ZW43alhiRHZvVGo3Ul9sdk54RV9ybVR0dFhlTm82eWJFbmFBbC1IaEF5SkZCNkJjaWFwUUxlenhldGk1SzdpRV9DRENTdVhHdUY3TlhRSDNjSlc1ZFNaQmh0TVZm?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMinwFBVV95cUxNam5HbjhFVXJUc0FYeWxzRFBMNlRpdk50d1dwc2RPM2J2Zi0tS05vcHlBRVFUQm1xNWtVRkplWUp4S1NuX0Q5QjRlbDd5QXZoWUNxWFp5akJ1RndQZnVOLU1mYThJMXVIcHpVRmJSNWRfeUNQUWZndnRPVjJDM0RpVk83VXhCUHd1NXlTRU1qYWtBb052SHR4SEJCQmtXLTA?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMirAFBVV95cUxPYnFDVFlEcHFzeXBEaTN4d0FxeXBmWGppcF9sWE52WEhydDl4TkNVQlNaRVdfMkNsSmxmWUYxQVMtTnB5eTdLc0ZScGU0d0JhLWtGTkhTbWxHR0tWX0VnaHFJdm53VWYzUV9zcTNrZ1RlVkRQSzk1Z1h0alRUei1VLVBkdVBremtGXzNXdzF0bjlkWGdVVktHcGFNRG9DbUQzSnhCeE1xdE5hZjh0?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiuwFBVV95cUxQTFVLUkpyS01XaWQ4Z2M4d1RwRXlLc1pvNVppUGt1dWlQWThHT1ZSSEtOUjNmcGNCRTBqV2RNNnYyTUY2NlpNaUsyR2Z4dGZYMnNBbHNSM1JCS0ZFZnA0dEh2SzlFREp0MWVudEhMcUx0YXllcUhRdmRjcTFEYWtQVUJwZVdSTTFMbElNb3VDQlRvSEhBeVE2bVV3WGFnTkZMNGJHUTdqdElvRnNMdzh2a0NxVFdsLVpVUnkw?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMivAFBVV95cUxPd3JvMEEwX1lmVG1MTFFLLURiS0N5YlIzN0VXbHZvb3piRXVJZzFKbTJseTlORWl3QXpkbHVNcEd2RlE4X1pUR2hpSjZtWUlmZUVNazc3WFcwLWprWGVsWFl1RERkdFowWmk5amtFYXdWakhzeDhfamRycFpnQXFZMGtYaV80NGZaMXQ4LXFWM2s3bXRoNlotVW9iR2J0bWtYWlZCZTJSZktBbGliamdRT0c2amFJSUZsSnFFddIBwgFBVV95cUxOQ2dmUEczdHotOEdfT3JDTzlfLVdFN2hRakxUb09LTWNlRWZXQUxTNTMwdWhEN1VnTHJBY3A5YjlpRURfX3ZwMkVORHZ0ajZ4aE1Nckt5ZnF1YVl1YU9RZDJ3ZGxMSUVkQVdqLVh4ODJYY2ljYkt4eURoLXVtdFNncUl5OHpESWE3azVseFFWS0dRREx6cFc1SzZiTEU1dno0M3dkS3I2ci1vVHIzWlF2aUljaGo5a1FRZDJRWlRkTG02Zw?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiZkFVX3lxTE9pX0JEenVSMFRYZ09XUEx1U3NBV3AtVVRWdnpxb2h1UHVqODZtRmVteW00M0twbXpiMjItaGFGQ1RpSDFSVnlRREp3Rkw5ZUp2NjlseEd6VW5BTWtONzc3bDJOX3Y3UQ?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMisAFBVV95cUxQekkza3p5UjlobkdVME82UXZIS1N5M0hYNUt1RVJ5NVNDb1hJWXJmZWdrcE5xOEE0M0tETlMzeHVERXI2UW1PYktXLWJtd3hCeER0TldkcjZ4a2luUHdINmsyWG94SHlGRHJOVURIdm9lSGJXX2VibVJ4djdvek9IYW1xMXpsX1J5WG5KN3l6Nl90amswN2xZQWU3TkY2Q2xSOV9fWmd3bEJqSjJLY2N5cQ?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMixwFBVV95cUxPcFVJcVI3WXRnSEpIVUxOSkt1MzhZQ3BoRVdvR1h3c2M1X2djX3RyRG1Mb2c1T3JEV3BxakdwcllPNXZKRTNVY21MMlZjaUxKYnRzX1Q4TUdjbVpqc05vRTN4VTZsMVExYWM5bEhFMGRDcE5KVV9iMFl1a1U0a3o5QkRZUVRWOE04U3JsQzFvcFFCUjVlQTZGS1pHazhFYi1sVVpsampFdFNxNmVRN0FJSVhqS2VKTUJPMnpSTjlGZUh0RU1qQ0FF?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMitAFBVV95cUxQbFF1RFlYaGkxMUNLY1ZKNTljeGNPRGdtTDVEdTg3Z1VNeEJmWGpnb0kyem5VOGFhWjBNam1ZM2d4dm5IdHNabll1Ui00bVFxNDg1dktseDdLdmktMDNNenlQY2xObnJvaFJhY1d2QXRTbU9jbk5UN3c3djd3RnRSZHZKbUxCTkNxMTRQQnJ4NE9na1ZJb2xQcGhzMG9yMVdseW1HaUhTMVNwUHV2UnEyRWxpY2k?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiswFBVV95cUxPbjBIbW9hYk90UFJNbnRiU0xMU1ZDRjZLOGZQcEVEXzNESG1uU1ZYMGVFRTNXTUNHVXFGdU54TENhMEZXTC1jYmhqYzFwODYySW1rN2JrbVhrOEVjVUwwM0U1cnpTUUswclVCS3pNY0g2ZUZiazBWQzc4Q1o3bWo0cExkYjNNM0tscXdETGxWOWo3OVgtOWNsUGJvQTRZYXlTVWh6REt5Yi12QUl5NGNqZTduNNIBuAFBVV95cUxOcTFBNWg2RDN5bDZOY3hyWDItMjVzbnEzTGE3d3BQZnA3R0pIUzhZdTJjM1VseGFhRnpva1ZzUldSMzlEb3lKbTg2Rkt2bGIxb3BBMDRMS3ZFN0oySmlzRUFydUFjUFlBZVZKNHlRa3E1ZmlTdmNyWUhRT21uTWZPSGJRZmc1ck9WUHFtNFpKWUxfWjRyazVJVkkzUnUyTTlsOG1ZczNUUlBVMFhnNV9PMzRtQ1FDZ3px?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiyAFBVV95cUxPOWxBSDdaSk9MZ0lJWDItODllb01za1FWLW5pV09wbVJIVlRFLUxuWE16Njg0M3g1aG1LSXJqRmdzNDZtb0V0bDJxRmNmYnllR3BYWTRralFTcHlrd3NOd0VaLXg5WG5sVk04UWRnWnl6cHFCeGM4eEJ5cmhzNWRSUHdIQTNrWW5OaXJSRzdVdDBJZ0RTVjY4VXc1c2RybkZrNXdsLTRxZC1uNWhNNG5NM0VrS2NmY0xwRGUtNVVoRHFTS3Eyb0o5eQ?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiiwFBVV95cUxOcXNBcGhsWHlwRXEzTFRKNG12ZnMwZmV1T1VhaVBRaU9lalBob0wyd3o3T2VoM3htN1R3ck5sVW9TNTFaNGhDa190ejlaWXF0MVBkcWNiWkVfSjEwNVJrVDVwWXBGTW5LTG96M2tqUWw4U1hLSVRYVl90TUdnaTRnOWN1akRQcmwxc29v?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMixgFBVV95cUxOU0FlYTRiWVR0d0FIbE9zZGpXYTRtd2NhTW5sRVMtUWxPWXBPakdQOTRabVZUMFkwNFhYRURUZmVhczdFLTh0bjBFMS15WE9fdGp2R3VBRlhLT2ZIS2FLaTNDd2VKUjY0aW9wY2VIbEQwaGo4TmlHNHVCaWEyYUlLUDNGRG5BZ1FXZUUzNEhuSFpTZnB4SnE2d2RuRU5ZWElaNzBxdmlDTnZ0dUM1SlkxYnFURGlYMjhoS2VkSFNKTjBNUmNsX1E?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMi_AFBVV95cUxOQ2NCUjM3RXR2bXo0S29WNTRubjBfd3FaOEZSR0lVR1FKNVJNU3AzOVIza0NhNXZ3NVZNQ0hSN0FJSUlFa1V5bEczYnItY3dMYVRFdHZQYmhNVDRESEFOSi1tdzRCRTYyWFoxa3lPdzlXZWgxQWx0eTMwS3FsWUYzajBVZGp2amMxRkU4YTlrSWU3Q3VPb2Q4UGxCTHdNZW5jWWctb1hyX3NyWDc2Q05oOUlrdDA3LVdPYlVOMXNmQmM3V0ozMDRHTlh0SHZWU1RPbHhpR0hjUUlvc01RdHZVUjhUNVByVENzdTlOYjM0ZVU1bnRLYkxxdHY4cG4?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMib0FVX3lxTE5mVnk4bGVoY2ZHRDlFWlc2a2xSSTM2X241SmpmT0hoaWFBVEhzTG1NQ3M2NzhNeExEX0VmNnB3OU9YcnZBelA1VXlHb1JEVmxFSFZ4TW5tbEhfNy1TVHdjSlQ4U2FIZFZoQWU5X0hZVQ?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMixgFBVV95cUxOaXFPQnZ1QTlxOHlLOTB0ejRsRXFhNkRtVi1fYnV4Q3M2ck1tekpueHlna1JZUUQxZ1g4ZnBQd0NMR0EzQ1dQVWgxRy1xa2F5MmhuTnRBQ0pWbjl3SjM3d19nNnZ5bTVMNmMzQTg5Nl9RQ2tUNTlLc3hpOFdPX2s1T2tydGZnUnY4ejNkRGRnc0ZRbV9GZTl0RzF6X3pxSkRZYThuYjRnMEQ2dEx2LVpKTTNOWnEybHA0V1hIRUZfY010U2FiU1HSAcsBQVVfeXFMUHMyOFNXOWlhMWdSMGxrUWZRRmI5eEJxWVZLMkdOT2RGLVR3NFZIMnNIVUZZWlRWMmlaakQ1MGZ2dFpvczdpQWV5VGlKZjVwMHhYNTNDajZDb1V2QXJmdTlldUo4QXdIaWNEbTB3eWVtTFo4NGpyUnZVeXhIakVMaWR0TUpPZTZySDNPd0hONDQ0ekQ4UndxVUxhQVVOOE9WT0JmZ20xTURCVG5aS0MtNGVjZUVYX0l5WExDTm0xZ2VzZzNvTUlwa0Y0bVk?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMicEFVX3lxTE92VTFhbzUyMDNxM2VKT19GYko3RFJGQjV2NmpRa0NMaDE4Y0NMWktaVnlYbE0ydEVKMzY0VU45VkJ1OXJxalNQdnd1WXJubTctekd3N0RoUEh5UGF3VHdvMVpBVEFkMG44WlE3M1ZKcDI?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiywFBVV95cUxQVU9CRC1laGtHUXMwMi1wc2xxRnNBNkp4TUhCcXZQQk5kN1hIcTVxakxaZjk3OV9zY2JSajVJZC1IcWVlUnBaQU0xYW50Yks2eWgzeG5vUnIzOUw4SXc4TC1hNmlTTTU1cURfSTd2ZXhPQ3FrNkRXR1RCb0Y0dHdpMUxtNENnRk8zMjVFc3dSZ04xbFN4OFhmR0Y5OVZScFMzSkZQQ3NRV2hvY0FKc3FvOFFablJVZ1VTMHJKOVJpTTdEdVBuQmh0QzFzRQ?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiggFBVV95cUxNaVZ5VmFFQXZkOTdaMUNDcVZWU1VnOENoTmQydEtjdFlrYTZWb1lHTWpfdTJCYl9YYWM5d0p1aEJGZ0cyWkEwMHVpd0FrVG5sVTZNVkx4Vi1RLXZZQmZvTDdveWhfZkF2Z25oUjMxY3oyczlxQWlfcVdQd2lMMUl6eXZn?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMitAFBVV95cUxQRm9tVmMtUGpTa1A1MUREOW1xemRUVWR2ZG9GQl9reU9wdUxvUlJ6eWFkVHpsVTkzZWMyaHVzMDJ6MEVsQmtRR3NocEhoLUhPWXhnU1NSd1RKeXF1SGxoT09CT1kxRi1kNXRrM2NrdzdGeXlSSFlvS1NzenN3MkE4RkpMbml5NkZBVGpsX3RtcTBlVzI2Q1BaaW5CWFpkNFZrSjh3ZFJNanNrNVB0eG9EVGJNeVPSAbcBQVVfeXFMTlBSUm9adjVpY0Z6eEVzcFRqN0V3aVZsSGpKYzBpYXZkRUVFTUhkZFFPdWRlUlB0aG9LSHl0aWhrbGlweWxLT19ESmJMTmNjR0c4YlBZUnpvNVdMaTNsY1VIWjN6Vk5WSDl3di1wTEdxOGl5MWI3T0g1VTJSWlN2UERzdlVpR1ZnOHFnRGlzTm9LenRWNWY0dkVLTzJycjUwYmRXMkFjQ016WW91amFkT2ZkZzVrZTc0?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMidEFVX3lxTE40YXc2MHpfek1SVFdOMEdsUWlMZHc2eG5PWHFManV5cEJRcjh2NXJCbVJFTUMyWUt6VERRTkM0OEU3N0xHc1FkdGlITFVIdmRwNXhnRlpHcGFlaU1lTWNYN2tsR1NRelhrOTBEeExWVEZXN3U2?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMiU0FVX3lxTE1UX1hPQjNxVmgydzg1cUtJbVhqQ0UtQVRGMGVLRENPQlE5WjFEOGZ2THJvRDZUdTFaOXk3cTV5NzlFWW5DRGpJY3RxbjVmaGlsT0I0?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMitAFBVV95cUxPT19FempCU2g0UGNKcjE1blpvaWNmX053UkhuZUFPYVRrcTY5YmF2aUt6SG12di04QmJxZ1JrQlFuWnNhWVNyTEpPT2huc00xN3FhT1VsSGs5VXpTY3VWN1pJamhXZTE4SldUTldPNlpxNHJYUG96QVdZM1BmbFI2NG4zanB0cWZqb1gteFRPRXRRYmJXUU4wMkF6VlVwVk5vMUg4R0tITm1oclNBekE4RlJSZ2Q?oc=5", Unresolved: true},
	{Collector: "gnews", URL: "https://news.google.com/rss/articles/CBMikAFBVV95cUxPVDBkY29abjQwN0puV3A1RjBGUHExcldoSTJvVnFiMUxZelhtNTlSVWhSaXhSeW1YaWFnWXlXZk9nUzBLS0dmaXdaaFhGWDlVa3ZFMTY3WU1fY183V3I1YS04S3JOb05OSXRYT0lMWFJfMjhTTkhhOWRIZDlrNG1sN25DSHJxd2pnUGRoU0dUZ2U?oc=5", Unresolved: true},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=Gm8OTGW3-QU"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=-UKiPkhS6RE"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=hKO4ogm-cEY"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=abicYRmUwbo"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=LcoA1DoCU2k"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=5uxYM0qQ1qg"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=HOx4zKKxvS8"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=2U3wwANrvLk"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=LbsOW1qAfQE"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=fgQWRws_HYY"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=RDJeAzXP0FA"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=FL5qyiTgTjc"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=179R0GisyN8"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=PozNijpOS4s"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=jbxjIAQCnFg"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=QPEm_kM64M8"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=IYZRhvgC7s8"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=VjxtzXmrqw0"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=eHu0968x6LQ"},
	{Collector: "ytdlp", URL: "https://www.youtube.com/watch?v=7SJbnMSd2v0"},
	{Collector: "portal", URL: "https://uji-xss.invalid/berita/banjir-jakarta", NativeID: "e2e-xss-judul"}, // post uji XSS (fixture.XSSItem)
	{Collector: "portal", URL: "https://20.detik.com/detikupdate/20261130-261130070/video-mendagri-ada-107-bencana-banjir-dan-longsor-selama-november-2026"},
	{Collector: "portal", URL: "https://20.detik.com/detikupdate/20261130-261130068/video-bmkg-prediksi-curah-hujan-di-ri-sangat-tinggi-hingga-mei-2027"},
	{Collector: "portal", URL: "https://megapolitan.kompas.com/read/2026/11/26/17151681/jakarta-selatan-siaga-banjir-kali-dan-saluran-air-dikeruk"},
	{Collector: "portal", URL: "https://megapolitan.kompas.com/read/2026/11/26/20100041/hujan-mulai-mengintai-bagaimana-kesiapan-jakarta-selatan-hadapi-banjir-"},
	{Collector: "portal", URL: "https://www.antaranews.com/berita/5889263/kai-matangkan-kesiapan-operasional-dan-pelayanan-hadapi-nataru"},
	{Collector: "portal", URL: "https://www.antaranews.com/berita/5889027/mendagri-minta-pemda-siaga-bencana-tanpa-picu-kepanikan-warga"},
	{Collector: "portal", URL: "https://republika.co.id/berita/tpb98p348/unjuk-kemampuan-pebasket-putri-lintas-generasi-di-csp-cup-2026-berakhir-ini-daftar-juaranya"},
	{Collector: "portal", URL: "https://republika.co.id/berita/tp9tlv282/banjir-dan-longsor-terjang-sukabumi-jembatan-terputus-hingga-puluhan-rumah-rusak"},
	{Collector: "portal", URL: "https://daerah.sindonews.com/read/1777945/6/puncak-musim-hujan-februari-2027-pramono-ungkap-ancaman-banjir-jakarta-1796026278"},
}
