// A minimal polyfill for `navigator.clipboard.writeText()` that works most of the time in most modern browsers.
// Note that on Edge this may call `resolve()` even if copying failed.
// See https://github.com/lgarron/clipboard-polyfill for a more robust solution.
// License: public domain
function copyTextFromElement(element) {
  return new Promise(function (resolve, reject) {

    /********************************/
    var range = document.createRange();
    range.selectNodeContents(document.body);
    document.getSelection().addRange(range);
    /********************************/

    var success = false;
    function listener(e) {
      var content = element.textContent;
      e.clipboardData.setData("text/plain", content);
      e.preventDefault();
      success = true;
    }
    document.addEventListener("copy", listener);
    document.execCommand("copy");
    document.removeEventListener("copy", listener);

    /********************************/
    document.getSelection().removeAllRanges();
    /********************************/

    success ? resolve() : reject();
  });
};

$(function () {
  mrcPageReady()
});

function registerHandlers(game) {
  let inputFile = $('#' + game + 'FilesInput');
  let addButton = $('#' + game + 'AddButton');
  let generateButton = $('#' + game + 'GenerateButton');
  let filesContainer = $('#' + game + 'Files');
  let navItem = $('#' + game + 'Nav')[0]
  let files = []
  inputFile.change(function () {
    inputFileChange(generateButton, inputFile, files, filesContainer);
    $(this).val('') // Makes it possible to add, remove, add same file
  });
  addButton.click(function () {
    inputFile.click();
  });
  generateButton.click(function () {
    callBackend('/api/' + game,
      files,
      $('#' + game + 'Progressbar'),
      $('#' + game + 'Images'))
  });
  navItem.className += ' active'
}

function inputFileChange(generateButton, inputFile, files, filesContainer) {
  generateButton.attr("disabled", true);
  let newFiles = [];
  for (let index = 0; index < inputFile[0].files.length; index++) {
    generateButton.attr("disabled", false);
    let file = inputFile[0].files[index];
    newFiles.push(file);
    files.push(file);
  }

  newFiles.forEach(file => {
    let fileElement = $('<option>').text(file.name);
    fileElement.data('fileData', file);
    filesContainer.append(fileElement);

    fileElement.click(function (event) {
      let fileElement = $(event.target);
      let indexToRemove = files.indexOf(fileElement.data('fileData'));
      fileElement.remove();
      files.splice(indexToRemove, 1);

      if (filesContainer.children().length == 0) {
        generateButton.attr("disabled", true);
      } else {
        generateButton.attr("disabled", false);
      }
    });
  });
}

function callBackend(url, files, progressbar, imageContainer) {
  let formData = new FormData();
  files.forEach(file => {
    formData.append('file', file);
  });

  imageContainer.empty();
  progressbar.show();
  $.ajax({
    url: url,
    data: formData,
    type: 'POST',
    success: function (data) {
      progressbar.hide();
      imageContainer.html(data);
    },
    error: function (data) {
      progressbar.hide();
      console.log('ERROR !!!');
    },
    cache: false,
    processData: false,
    contentType: false
  });
}

function registerPresetHandlers(game) {
  let controllerSelect = $('#' + game + 'ControllerSelect');
  let progressbar = $('#' + game + 'Progressbar');
  let imageContainer = $('#' + game + 'Images');
  let navItem = $('#' + game + 'Nav')[0];
  if (navItem) {
    navItem.className += ' active';
  }

  let activeRequest = null;

  function loadSelectedPreset() {
    let controller = controllerSelect.val();
    if (!controller) {
      return;
    }
    if (activeRequest) {
      activeRequest.abort();
      activeRequest = null;
    }
    imageContainer.empty();
    progressbar.show();
    let xhr = $.ajax({
      url: '/api/' + game,
      data: { controller: controller },
      type: 'GET',
      success: function (data) {
        if (xhr !== activeRequest) {
          return;
        }
        activeRequest = null;
        progressbar.hide();
        imageContainer.html(data);
      },
      error: function (_jqXHR, textStatus) {
        if (textStatus === 'abort' || xhr !== activeRequest) {
          return;
        }
        activeRequest = null;
        progressbar.hide();
        imageContainer.html('<p class="text-danger">Failed to generate reference card for selected controller.</p>');
      }
    });
    activeRequest = xhr;
  }

  controllerSelect.change(loadSelectedPreset);
  loadSelectedPreset();
}
