var clipboard_dialog = {
    init: function() {
        $('#dlg-clipboard #set-clipboard').click(clipboard_dialog.set);
        $('#dlg-clipboard #get-clipboard').click(clipboard_dialog.get);
        $('#clipboard-type').change(clipboard_dialog.type_changed);
    },
    modal: function() {
        clipboard_dialog.revokeURL();
        clipboard_dialog.type_changed();
        $('#dlg-clipboard textarea').val('');
        $('#clipboard-preview').hide().attr('src', '');
        $('#clipboard-download').hide().attr('href', '');
        $('#dlg-clipboard').modal();
    },
    type_changed: function() {
        var type = $('#clipboard-type').val();
        $('#dlg-clipboard textarea').toggle(type === 'text');
        $('#clipboard-file').toggle(type !== 'text');
    },
    status: function(text) {
        $('#clipboard-status').text(text || '');
    },
    revokeURL: function() {
        if (clipboard_dialog.url) {
            URL.revokeObjectURL(clipboard_dialog.url);
            clipboard_dialog.url = '';
        }
    },
    set: function() {
        var type = $('#clipboard-type').val();
        var form = new FormData();
        form.append('type', type);
        if (type === 'text') {
            form.append('data', $('#dlg-clipboard textarea').val());
        } else {
            var file = $('#clipboard-file')[0].files[0];
            if (!file) {
                clipboard_dialog.status('请选择文件');
                return;
            }
            form.append('file', file);
        }
        fetch(withToken('/clipboard'), {method: 'POST', body: form}).then(function(response) {
            if (!response.ok) {
                return response.text().then(function(message) { throw new Error(message); });
            }
            clipboard_dialog.status('已设置受控端剪贴板');
            $('#dlg-clipboard').modal('hide');
        }).catch(function(error) {
            clipboard_dialog.status('设置失败：' + error.message);
        });
    },
    get: function() {
        fetch(withToken('/clipboard?format=json'), {cache: 'no-store'}).then(function(response) {
            if (!response.ok) {
                throw new Error('HTTP ' + response.status);
            }
            return response.json();
        }).then(function(item) {
            clipboard_dialog.revokeURL();
            var binary = atob(item.Data || '');
            var bytes = new Uint8Array(binary.length);
            for (var i = 0; i < binary.length; i++) {
                bytes[i] = binary.charCodeAt(i);
            }
            var blob = new Blob([bytes], {type: item.MIME || 'application/octet-stream'});
            if (item.Type === 1) {
                var text = new TextDecoder('utf-8').decode(bytes);
                $('#dlg-clipboard textarea').val(text);
                clipboard_dialog.status('已读取文本');
                return;
            }
            var url = URL.createObjectURL(blob);
            clipboard_dialog.url = url;
            if (item.Type === 2) {
                $('#clipboard-preview').attr('src', url).show();
                clipboard_dialog.status('已读取 PNG 图片');
            } else if (item.Type === 3) {
                $('#clipboard-download').attr('href', url).attr('download', item.Name || 'clipboard.bin').show();
                clipboard_dialog.status('已读取文件，请下载保存');
            }
        }).catch(function(error) {
            clipboard_dialog.status('读取失败：' + error.message);
        });
    }
};
$(document).ready(clipboard_dialog.init);
