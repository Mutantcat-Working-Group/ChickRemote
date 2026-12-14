var page = {
    init: function() {
        page.canvas = document.getElementById('vnc');
        page.ctx = page.canvas.getContext('2d');
        // bind events
        $('#vnc').bind('dragstart', function() {
            return false;
        });
        $('#vnc').mousemove(page.mousemove);
        $('#vnc').mousedown(page.mousedown);
        $('#vnc').mouseup(page.mouseup);
        $('#vnc').contextmenu(page.right_click);
        $('#vnc').keydown(page.keydown);
        $('#vnc').keyup(page.keyup);
        $('#vnc').mousewheel(page.wheel);
        $('#quality').change(page.ctrl);
        $('#show-cursor').change(page.ctrl);
        $('#cad').click(page.cad);
        $('#clipboard').click(clipboard_dialog.modal);
        $('#auto-clipboard').change(page.toggleAutoClipboard);
        $('#vnc').bind('paste', page.paste);
        $('#fullscreen').click(page.fullscreen);
        page.initClipboard();
        // connect
        page.connect();
        setInterval(page.update_info, page.secs*1000);
    },
    connect: function() {
        var quality = $('#quality').val();
        var show_cursor = $('#show-cursor').prop('checked');
        $.post(withToken('/new?quality='+quality+'&show_cursor='+show_cursor), function(ret) {
            page.id = ret;
            page.ws = new WebSocket(withToken('ws://'+location.host+'/ws/'+ret));
            page.ws.onmessage = function(e) {
                if (typeof e.data === 'string') {
                    page.handleMessage(e.data);
                } else {
                    page.render(e);
                }
            };
            page.ws.onclose = page.closed;
        });
    },
    render: function(e) {
        page.fps++;
        var reader = new FileReader;
        reader.onload = function() {
            var dv = new DataView(this.result);
            var screen_width = dv.getUint32(0, false);
            var screen_height = dv.getUint32(4, false);
            if (screen_width != page.canvas.width ||
                screen_height != page.canvas.height) {
                page.canvas.width = screen_width;
                page.canvas.height = screen_height;
            }
            var dx = dv.getUint32(8, false);
            var dy = dv.getUint32(12, false);
            var dwidth = dv.getUint32(16, false);
            var dheight = dv.getUint32(20, false);
            var size = dv.getUint32(24, false);
            page.bandwidth += size;
            var id = page.ctx.getImageData(dx, dy, dwidth, dheight);
            var data = new Uint8Array(this.result.slice(28));
            var buf = id.data;
            for (var i = 0; i < buf.length; i++) {
                buf[i] = data[i];
                if (i % 4 == 3) {
                    buf[i] = 255; // alpha
                }
            }
            page.ctx.putImageData(id, dx, dy);
        };
        reader.readAsArrayBuffer(e.data);
    },
    ctrl: function() {
        var quality = $('#quality').val();
        var show_cursor = $('#show-cursor').prop('checked');
        $.post(withToken('/ctrl'), {
            quality: quality,
            show_cursor: show_cursor
        });
    },
    cad: function() {
        if (!page.ws) {
            return;
        }
        page.ws.send(JSON.stringify({action: 'cad'}));
    },
    mousemove: function(e) {
        if (!page.ws) {
            return;
        }
        page.ws.send(JSON.stringify({
            action: 'mouse',
            payload: page.get_pointer(e)
        }));
    },
    mousedown: function(e) {
        if (!page.ws) {
            return;
        }
        var pointer = page.get_pointer(e);
        pointer.button = 'left';
        pointer.status = 'down';
        page.ws.send(JSON.stringify({
            action: 'mouse',
            payload: pointer
        }));
    },
    mouseup: function(e) {
        if (!page.ws) {
            return;
        }
        var pointer = page.get_pointer(e);
        pointer.button = 'left';
        pointer.status = 'up';
        page.ws.send(JSON.stringify({
            action: 'mouse',
            payload: pointer
        }));
    },
    right_click: function(e) {
        if (!page.ws) {
            return;
        }
        var pointer = page.get_pointer(e);
        pointer.button = 'right';
        pointer.status = 'down';
        page.ws.send(JSON.stringify({
            action: 'mouse',
            payload: pointer
        }));
        pointer.status = 'up';
        page.ws.send(JSON.stringify({
            action: 'mouse',
            payload: pointer
        }));
        return false;
    },
    get_pointer: function(e) {
        var width = parseInt($(e.target).css('width'), 10);
        var height = parseInt($(e.target).css('height'), 10);
        var x = e.offsetX - ((width - page.canvas.width) >> 1);
        var y = e.offsetY - ((height - page.canvas.height) >> 1);
        // page.ctx.beginPath();
        // page.ctx.arc(x, y, 5, 0, 2*Math.PI);
        // page.ctx.stroke();
        return {
            x: x,
            y: y
        }
    },
    keydown: function(e) {
        page.keyboard(e, 'down');
        return false;
    },
    keyup: function(e) {
        page.keyboard(e, 'up');
        return false;
    },
    keyboard: function(e, status) {
        if (!page.ws) {
            return;
        }
        // With automatic clipboard sync the paste handler forwards the text
        // and injects Ctrl/Cmd+V after the remote clipboard is ready. Sending
        // the user's own Ctrl+V here as well would paste twice.
        if (e.which === 86 && (e.ctrlKey || e.metaKey) && $('#auto-clipboard').prop('checked')) {
            return;
        }
        var key = '';
        if ((e.which >= 65 && e.which <= 90) || // a-z
            (e.which >= 48 && e.which <= 57)) { // 0-9
            key = String.fromCharCode(e.which).toLowerCase();
        } else if (e.which >= 112 && e.which <= 123) {
            key = 'f'+(e.which - 111);
        } else if (e.which == 8) {
            key = 'backspace';
        } else if (e.which == 46) {
            key = 'delete';
        } else if (e.which == 13) {
            key = 'enter';
        } else if (e.which == 9) {
            key = 'tab';
        } else if (e.which == 27) {
            key = 'esc';
        } else if (e.which == 38) {
            key = 'up';
        } else if (e.which == 40) {
            key = 'down';
        } else if (e.which == 39) {
            key = 'right';
        } else if (e.which == 37) {
            key = 'left';
        } else if (e.which == 36) {
            key = 'home';
        } else if (e.which == 35) {
            key = 'end';
        } else if (e.which == 33) {
            key = 'pageup';
        } else if (e.which == 34) {
            key = 'pagedown';
        } else if (e.which == 16) {
            key = 'shift';
        } else if (e.which == 17) {
            key = 'control';
        } else if (e.which == 18) {
            key = 'alt';
        } else if (e.which == 32) {
            key = 'space';
        } else if (e.which == 189) {
            key = '-';
        } else if (e.which == 187) {
            key = '=';
        } else if (e.which == 219) {
            key = '[';
        } else if (e.which == 221) {
            key = ']';
        } else if (e.which == 220) {
            key = '\\';
        } else if (e.which == 186) {
            key = ';';
        } else if (e.which == 222) {
            key = "'";
        } else if (e.which == 188) {
            key = ',';
        } else if (e.which == 190) {
            key = '.';
        } else if (e.which == 191) {
            key = '/';
        } else if (e.which == 91) {
            key = 'cmd';
        }
        page.ws.send(JSON.stringify({
            action: 'keyboard',
            payload: {
                key: key,
                status: status
            }
        }));
        console.log(e);
    },
    initClipboard: function() {
        page.clipboardETag = '';
        page.clipboardText = null;
        page.clipboardSuppressUntil = 0;
        page.pendingPastes = {};
        page.clipboardRequestSeq = 0;
        setInterval(page.pollClipboard, 2000);
    },
    toggleAutoClipboard: function() {
        if ($('#auto-clipboard').prop('checked')) {
            page.clipboardETag = '';
            page.pollClipboard();
        }
    },
    clipboardStatus: function(text) {
        $('#clipboard-status').text(text || '');
    },
    paste: function(e) {
        if (!$('#auto-clipboard').prop('checked') || !page.ws || page.ws.readyState !== WebSocket.OPEN) {
            return;
        }
        var data = e.originalEvent && e.originalEvent.clipboardData;
        var text = data && data.getData('text/plain');
        if (!text) {
            return;
        }
        e.preventDefault();
        if (text.length > 1024 * 1024) {
            page.clipboardStatus('剪贴板内容超过 1 MiB');
            return;
        }
        var request = Date.now() + '-' + (++page.clipboardRequestSeq);
        page.pendingPastes[request] = setTimeout(function() {
            delete page.pendingPastes[request];
            page.clipboardStatus('剪贴板设置超时，未执行粘贴');
        }, 7000);
        page.ws.send(JSON.stringify({
            action: 'clipboard',
            payload: {type: 'text', data: text, request: request}
        }));
        page.clipboardStatus('正在设置受控端剪贴板...');
    },
    handleMessage: function(raw) {
        var message;
        try {
            message = JSON.parse(raw);
        } catch (e) {
            return;
        }
        if (message.action !== 'clipboard_result' || !page.pendingPastes[message.request]) {
            return;
        }
        clearTimeout(page.pendingPastes[message.request]);
        delete page.pendingPastes[message.request];
        if (!message.ok) {
            page.clipboardStatus('粘贴失败：' + (message.error || '未知错误'));
            return;
        }
        var modifier = message.paste_key === 'command' ? 'command' : 'control';
        page.sendKey(modifier, 'down');
        page.sendKey('v', 'down');
        page.sendKey('v', 'up');
        page.sendKey(modifier, 'up');
        page.clipboardSuppressUntil = Date.now() + 3000;
        page.clipboardStatus('已粘贴到受控端');
    },
    sendKey: function(key, status) {
        if (page.ws && page.ws.readyState === WebSocket.OPEN) {
            page.ws.send(JSON.stringify({
                action: 'keyboard',
                payload: {key: key, status: status}
            }));
        }
    },
    pollClipboard: function() {
        if (page.clipboardPolling || !$('#auto-clipboard').prop('checked') || !document.hasFocus() ||
            !page.ws || page.ws.readyState !== WebSocket.OPEN) {
            return;
        }
        page.clipboardPolling = true;
        var headers = {};
        if (page.clipboardETag) {
            headers['If-None-Match'] = page.clipboardETag;
        }
        fetch(withToken('/clipboard?text_only=1'), {cache: 'no-store', headers: headers}).then(function(response) {
            page.clipboardETag = response.headers.get('ETag') || '';
            if (response.status === 304) {
                return null;
            }
            if (response.status === 204) {
                page.clipboardText = null;
                return null;
            }
            if (!response.ok) {
                throw new Error('HTTP ' + response.status);
            }
            return response.text();
        }).then(function(text) {
            if (text === null || text === page.clipboardText) {
                return;
            }
            page.clipboardText = text;
            if (!text || Date.now() < page.clipboardSuppressUntil || !navigator.clipboard || !navigator.clipboard.writeText) {
                return;
            }
            return navigator.clipboard.writeText(text).then(function() {
                page.clipboardStatus('已同步受控端剪贴板');
            }).catch(function() {
                page.clipboardStatus('浏览器拒绝写入剪贴板，请使用手动剪贴板');
            });
        }).catch(function() {
            // Polling is best-effort; a transient error must not disrupt VNC.
        }).then(function() {
            page.clipboardPolling = false;
        });
    },
    update_info: function() {
        var str = 'fps: '+parseInt(page.fps/page.secs)+
            ', bandwidth: '+humanize.bytes(page.bandwidth/page.secs)+'/s';
        page.fps = 0;
        page.bandwidth = 0;
        $('#info').text(str);
    },
    closed: function() {
        if (page.pendingPastes) {
            Object.keys(page.pendingPastes).forEach(function(request) {
                clearTimeout(page.pendingPastes[request]);
            });
            page.pendingPastes = {};
        }
        $('#closed').css('display', 'inline-block');
        $('#info').css('display', 'none');
    },
    fullscreen: function() {
        $('#vnc')[0].requestFullscreen();
    },
    wheel: function(e) {
        page.ws.send(JSON.stringify({
            action: 'scroll',
            payload: {
                x: parseInt(e.deltaX),
                y: parseInt(e.deltaY)
            }
        }));
        return false;
    },
    canvas: undefined,
    ctx: undefined,
    id: '',
    ws: undefined,
    secs: 2,
    fps: 0,
    bandwidth: 0
};
$(document).ready(page.init);