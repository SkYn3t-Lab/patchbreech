// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech
//
// The picture on the account page: once a file is chosen it is shown at
// once, can be dragged into place and zoomed, and what is inside the circle
// is what gets saved. Without this script the form still works and the
// portal keeps the middle of the picture.
(function () {
  'use strict';
  var form = document.getElementById('pictureform');
  var box = document.getElementById('crop');
  if (!form || !box || !window.createImageBitmap || !window.FormData || !window.fetch) return;

  var input = form.querySelector('input[type=file]');
  var plain = form.querySelector('button');
  var canvas = document.getElementById('cropview');
  var zoom = document.getElementById('cropzoom');
  var save = document.getElementById('cropsave');
  var cancel = document.getElementById('cropcancel');
  var said = document.getElementById('cropsaid');
  var view = canvas.getContext('2d');
  var side = canvas.width;

  // The picture, how much it is enlarged, the least that still fills the
  // square, and where its top left corner is in the square.
  var picture = null, scale = 1, least = 1, left = 0, top = 0;

  function say(text) {
    said.textContent = text;
    said.hidden = !text;
  }

  // keep stops the picture from leaving a gap at any edge.
  function keep() {
    left = Math.min(0, Math.max(side - picture.width * scale, left));
    top = Math.min(0, Math.max(side - picture.height * scale, top));
  }

  function paint(on, size, guide) {
    var k = size / side;
    on.clearRect(0, 0, size, size);
    on.drawImage(picture, left * k, top * k, picture.width * scale * k, picture.height * scale * k);
    if (!guide) return;
    // Everything outside the circle is dimmed: the picture is shown round.
    on.save();
    on.fillStyle = 'rgba(0, 0, 0, 0.55)';
    on.beginPath();
    on.rect(0, 0, size, size);
    on.arc(size / 2, size / 2, size / 2, 0, 2 * Math.PI, true);
    on.fill('evenodd');
    on.restore();
  }

  function draw() {
    keep();
    paint(view, side, true);
  }

  function close() {
    picture = null;
    box.hidden = true;
    plain.hidden = false;
    say('');
  }

  input.addEventListener('change', function () {
    var file = input.files && input.files[0];
    if (!file) { close(); return; }
    createImageBitmap(file).then(function (bitmap) {
      picture = bitmap;
      least = side / Math.min(bitmap.width, bitmap.height);
      scale = least;
      left = (side - bitmap.width * scale) / 2;
      top = (side - bitmap.height * scale) / 2;
      zoom.value = 100;
      say('');
      box.hidden = false;
      plain.hidden = true;
      draw();
      canvas.focus();
    }, function () {
      close();
      box.hidden = false;
      canvas.hidden = true;
      say('That file could not be read as a picture. Choose a PNG, JPEG or GIF.');
    }).then(function () {
      if (picture) canvas.hidden = false;
    });
  });

  // Zooming keeps whatever is at the middle of the square at the middle.
  zoom.addEventListener('input', function () {
    if (!picture) return;
    var next = least * zoom.value / 100;
    var mid = side / 2;
    left = mid - (mid - left) * next / scale;
    top = mid - (mid - top) * next / scale;
    scale = next;
    draw();
  });

  var held = null;
  canvas.addEventListener('pointerdown', function (e) {
    if (!picture) return;
    held = { x: e.clientX, y: e.clientY };
    canvas.setPointerCapture(e.pointerId);
  });
  canvas.addEventListener('pointermove', function (e) {
    if (!held) return;
    // The square is drawn smaller on the page than it is inside.
    var k = side / canvas.getBoundingClientRect().width;
    left += (e.clientX - held.x) * k;
    top += (e.clientY - held.y) * k;
    held = { x: e.clientX, y: e.clientY };
    draw();
  });
  function drop() { held = null; }
  canvas.addEventListener('pointerup', drop);
  canvas.addEventListener('pointercancel', drop);

  canvas.addEventListener('keydown', function (e) {
    var step = { ArrowLeft: [-12, 0], ArrowRight: [12, 0], ArrowUp: [0, -12], ArrowDown: [0, 12] }[e.key];
    if (!picture || !step) return;
    e.preventDefault();
    left += step[0];
    top += step[1];
    draw();
  });

  cancel.addEventListener('click', function () {
    input.value = '';
    close();
    input.focus();
  });

  save.addEventListener('click', function () {
    if (!picture) return;
    var out = document.createElement('canvas');
    out.width = out.height = 512;
    paint(out.getContext('2d'), 512, false);
    save.disabled = true;
    say('');
    out.toBlob(function (blob) {
      var data = new FormData();
      data.append('csrf', form.elements.csrf.value);
      data.append('picture', blob, 'picture.png');
      fetch(form.action, { method: 'POST', body: data, credentials: 'same-origin' }).then(function (answer) {
        if (answer.ok) {
          // The page is loaded again so that the new picture is everywhere on it.
          window.location.assign('/account?saved=picture');
          return;
        }
        save.disabled = false;
        say(answer.status === 400 ? 'The portal did not accept that picture. Choose another PNG, JPEG or GIF.' :
          'The picture was not saved: the portal answered ' + answer.status + '. Sign in again if you were signed out, then try once more.');
      }, function () {
        save.disabled = false;
        say('The picture was not saved: the portal could not be reached. Try again.');
      });
    }, 'image/png');
  });
})();
