function arg(key) {
    var url = new URL(location.href);
    return decodeURIComponent(url.searchParams.get(key));
}
function withToken(url) {
    var token = new URL(location.href).searchParams.get('token');
    if (!token) {
        return url;
    }
    var target = new URL(url, location.href);
    target.searchParams.set('token', token);
    return target.toString();
}
function escape(htmlStr) {
    return htmlStr.replace(/&/g, "&amp;")
          .replace(/</g, "&lt;")
          .replace(/>/g, "&gt;")
          .replace(/"/g, "&quot;")
          .replace(/'/g, "&#39;");
}
// Embedded desktop sessions are cross-site iframes, so SameSite=Strict
// cookies are not reliable. Carry the one-time dashboard token through
// same-origin navigations and form submissions as well.
if (new URL(location.href).searchParams.get('token')) {
    document.addEventListener('click', function(event) {
        var anchor = event.target && event.target.closest ? event.target.closest('a[href]') : null;
        if (!anchor || anchor.target === '_blank') {
            return;
        }
        var target = new URL(anchor.href, location.href);
        if (target.origin === location.origin && !target.searchParams.has('token')) {
            anchor.href = withToken(target.toString());
        }
    }, true);
    document.addEventListener('submit', function(event) {
        var form = event.target;
        if (!form || form.method.toLowerCase() === 'dialog') {
            return;
        }
        var target = new URL(form.action || location.href, location.href);
        if (target.origin === location.origin && !target.searchParams.has('token')) {
            form.action = withToken(target.toString());
        }
    }, true);
}
var humanize = {
    bytes: function(n) {
        return humanize.humanate_bytes(n, 1024, ['B', 'KB', 'MB', 'GB', 'TB', 'PB', 'EB'])
    },
    humanate_bytes: function(n, base, sizes) {
        if (n < 10) {
            return n+'B';
        }
        var e = Math.floor(humanize.logn(n, base));
        var suffix = sizes[e];
        var val = Math.floor(n/Math.pow(base, e)*10+0.5) / 10
        return val.toFixed(1)+suffix;
    },
    logn: function(n, base) {
        return Math.log(n) / Math.log(base)
    }
};