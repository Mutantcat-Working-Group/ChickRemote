var page = {
    clipboardMaxLength: 1024 * 1024,
    init: function() {
        var element = document.getElementById('terminal');
        page.terminal = new Terminal({
            renderType: 'canvas'
        });
        page.terminal.open(element);
        page.bindClipboard(element);
        page.terminal.writeln('正在连接...');
        $.post(withToken('/new'), function(ret) {
            page.id = ret;
            page.websocket = new WebSocket(withToken('ws://'+location.host+'/ws/'+ret));
            page.websocket.onclose = page.onclose;
            page.terminal.reset();
            page.terminal.loadAddon(new AttachAddon.AttachAddon(page.websocket));
            document.getElementById('terminal').style.height = (window.innerHeight-1) + 'px';
            var fit = new FitAddon.FitAddon();
            page.terminal.loadAddon(fit);
            fit.fit();
            page.resize();
        }).fail(function(xhr) {
            page.terminal.writeln('连接失败：'+xhr.responseText);
        });
    },
    bindClipboard: function(element) {
        // Capture paste before xterm's hidden textarea handles it, so text is sent only once.
        element.addEventListener('paste', function(event) {
            if (!page.isTerminalFocused(element)) {
                return;
            }
            var text = page.getPlainText(event);
            if (text === null) {
                // Let the browser/xterm textarea perform its normal paste fallback.
                return;
            }
            event.preventDefault();
            event.stopPropagation();
            page.terminal.paste(page.limitText(text));
        }, true);
        element.addEventListener('copy', function(event) {
            if (typeof page.terminal.hasSelection !== 'function' || !page.terminal.hasSelection()) {
                return;
            }
            var text = page.terminal.getSelection();
            if (!text) {
                return;
            }
            event.preventDefault();
            event.stopPropagation();
            if (page.setClipboardData(event, text) || page.writeClipboard(text)) {
                return;
            }
            page.copyWithTextarea(text);
        }, true);
    },
    isTerminalFocused: function(element) {
        if (typeof page.terminal.hasFocus === 'function') {
            return page.terminal.hasFocus();
        }
        var active = document.activeElement;
        return active === element || (active && element.contains && element.contains(active));
    },
    getPlainText: function(event) {
        var data = event && event.clipboardData;
        if (!data || typeof data.getData !== 'function') {
            return null;
        }
        try {
            return data.getData('text/plain');
        } catch (e) {
            return null;
        }
    },
    limitText: function(text, maxLength) {
        if (typeof text !== 'string') {
            return '';
        }
        var max = page.clipboardMaxLength;
        if (typeof maxLength === 'number' && isFinite(maxLength) && maxLength >= 0) {
            max = Math.floor(maxLength);
        }
        return text.length > max ? text.slice(0, max) : text;
    },
    setClipboardData: function(event, text) {
        var data = event && event.clipboardData;
        if (!data || typeof data.setData !== 'function') {
            return false;
        }
        try {
            data.setData('text/plain', text);
            return true;
        } catch (e) {
            return false;
        }
    },
    writeClipboard: function(text) {
        if (typeof navigator === 'undefined' || !navigator.clipboard || typeof navigator.clipboard.writeText !== 'function') {
            return false;
        }
        try {
            var result = navigator.clipboard.writeText(text);
            if (result && typeof result.then === 'function') {
                result.then(function() {}, function() {
                    page.copyWithTextarea(text);
                });
            }
            return true;
        } catch (e) {
            return false;
        }
    },
    copyWithTextarea: function(text) {
        var active = document.activeElement;
        var textarea = document.createElement('textarea');
        textarea.value = text;
        textarea.setAttribute('readonly', 'readonly');
        textarea.setAttribute('aria-hidden', 'true');
        textarea.style.position = 'fixed';
        textarea.style.left = '-9999px';
        textarea.style.top = '0';
        document.body.appendChild(textarea);
        textarea.select();
        try {
            document.execCommand('copy');
        } catch (e) {}
        document.body.removeChild(textarea);
        if (active && typeof active.focus === 'function') {
            active.focus();
        }
    },
    resize: function() {
        $.post(withToken('/resize'), {
            id: page.id,
            rows: page.terminal.rows,
            cols: page.terminal.cols
        });
    },
    onclose: function() {
        page.terminal.writeln('');
        page.terminal.writeln("\033[0;31m连接已断开！");
    },
    id: undefined,
    terminal: undefined,
    websocket: undefined
};
$(document).ready(page.init);