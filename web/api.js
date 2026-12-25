export async function post(url, body, signal) {
  const res = await fetch(url, {
    method: "POST",
    headers: { "X-Folio": "1", "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
  if (!res.ok) throw Error(await res.text());
  if (res.headers.get("Content-Type") === "image/png") return res.blob();
  return res.status === 204 ? null : res.json();
}
