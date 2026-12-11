const goneHtml = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="robots" content="noindex" />
    <title>410 Gone</title>
  </head>
  <body>
    <main>
      <h1>410 Gone</h1>
      <p>The Zenao blog has been permanently retired.</p>
    </main>
  </body>
</html>`;

const goneHeaders = {
  "Content-Type": "text/html; charset=utf-8",
  "X-Robots-Tag": "noindex",
  "Cache-Control": "public, max-age=3600",
};

export function GET() {
  return new Response(goneHtml, {
    status: 410,
    headers: goneHeaders,
  });
}

export function HEAD() {
  return new Response(null, {
    status: 410,
    headers: goneHeaders,
  });
}
