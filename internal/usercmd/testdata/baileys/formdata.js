// load: only
// want: log ok
const f = new FormData(); f.append('reqtype', 'fileupload'); f.append('fileToUpload', new Blob([Buffer.from('x')]), 'a.jpg'); console.log('ok')
