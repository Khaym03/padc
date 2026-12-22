package clippack

import (
	"encoding/json"
	"fmt"
	"strings"
)

// MergeControlRepoJSON losslessly merges incoming controlRepo.appmask JSON (e.g. from PAD clipboard)
// into existingJSON. Screens are matched by Name; within matching Screens, Controls are merged/updated
// by Name while preserving every untouched PAD field (InstanceId, Selectors, Tag, Handle, etc.).
func MergeControlRepoJSON(existingJSON, incomingJSON string) (merged string, screensAdded, controlsAdded int, err error) {
	inTrim := strings.TrimSpace(strings.TrimPrefix(incomingJSON, "\uFEFF"))
	if inTrim == "" {
		return existingJSON, 0, 0, nil
	}

	var inRoot map[string]json.RawMessage
	if err := json.Unmarshal([]byte(inTrim), &inRoot); err != nil {
		return "", 0, 0, fmt.Errorf("parse incoming controlRepo: %w", err)
	}
	var inScreensRaw []json.RawMessage
	if sRaw, ok := inRoot["Screens"]; ok {
		if err := json.Unmarshal(sRaw, &inScreensRaw); err != nil {
			return "", 0, 0, fmt.Errorf("parse incoming Screens: %w", err)
		}
	}
	if len(inScreensRaw) == 0 {
		return existingJSON, 0, 0, nil
	}

	exTrim := strings.TrimSpace(strings.TrimPrefix(existingJSON, "\uFEFF"))
	if exTrim == "" {
		// No existing repo yet: adopt incoming repo verbatim (pretty-formatted).
		for _, rs := range inScreensRaw {
			screensAdded++
			var sObj map[string]json.RawMessage
			if json.Unmarshal(rs, &sObj) == nil {
				var cRaw []json.RawMessage
				if json.Unmarshal(sObj["Controls"], &cRaw) == nil {
					controlsAdded += len(cRaw)
				}
			}
		}
		pretty, err := marshalPrettyCRLF(inRoot)
		return pretty, screensAdded, controlsAdded, err
	}

	var exRoot map[string]json.RawMessage
	if err := json.Unmarshal([]byte(exTrim), &exRoot); err != nil {
		return "", 0, 0, fmt.Errorf("parse existing controlRepo: %w", err)
	}
	var exScreensRaw []json.RawMessage
	if sRaw, ok := exRoot["Screens"]; ok {
		if err := json.Unmarshal(sRaw, &exScreensRaw); err != nil {
			return "", 0, 0, fmt.Errorf("parse existing Screens: %w", err)
		}
	}

	exScreens := make([]map[string]json.RawMessage, 0, len(exScreensRaw))
	screenIdxByName := make(map[string]int, len(exScreensRaw))
	for _, rs := range exScreensRaw {
		var sObj map[string]json.RawMessage
		if err := json.Unmarshal(rs, &sObj); err != nil {
			continue
		}
		name := unmarshalStringField(sObj["Name"])
		screenIdxByName[name] = len(exScreens)
		exScreens = append(exScreens, sObj)
	}

	for _, rs := range inScreensRaw {
		var inScreen map[string]json.RawMessage
		if err := json.Unmarshal(rs, &inScreen); err != nil {
			continue
		}
		sName := unmarshalStringField(inScreen["Name"])
		var inCtrlsRaw []json.RawMessage
		_ = json.Unmarshal(inScreen["Controls"], &inCtrlsRaw)

		exIdx, exists := screenIdxByName[sName]
		if !exists {
			screenIdxByName[sName] = len(exScreens)
			exScreens = append(exScreens, inScreen)
			screensAdded++
			controlsAdded += len(inCtrlsRaw)
			continue
		}

		// Merge controls inside the existing screen by Name (incoming updates existing control with same Name).
		var exCtrlsRaw []json.RawMessage
		_ = json.Unmarshal(exScreens[exIdx]["Controls"], &exCtrlsRaw)
		exCtrls := make([]json.RawMessage, 0, len(exCtrlsRaw)+len(inCtrlsRaw))
		ctrlIdxByName := make(map[string]int, len(exCtrlsRaw))
		for _, rc := range exCtrlsRaw {
			var cObj map[string]json.RawMessage
			if json.Unmarshal(rc, &cObj) == nil {
				ctrlIdxByName[unmarshalStringField(cObj["Name"])] = len(exCtrls)
			}
			exCtrls = append(exCtrls, rc)
		}
		for _, rc := range inCtrlsRaw {
			var cObj map[string]json.RawMessage
			if json.Unmarshal(rc, &cObj) != nil {
				continue
			}
			cName := unmarshalStringField(cObj["Name"])
			if idx, ok := ctrlIdxByName[cName]; ok {
				exCtrls[idx] = rc
			} else {
				ctrlIdxByName[cName] = len(exCtrls)
				exCtrls = append(exCtrls, rc)
				controlsAdded++
			}
		}

		mergedCtrlsBytes, err := marshalCompactRaw(exCtrls)
		if err != nil {
			return "", 0, 0, err
		}
		exScreens[exIdx]["Controls"] = mergedCtrlsBytes
	}

	screensBytes, err := marshalCompactRaw(exScreens)
	if err != nil {
		return "", 0, 0, err
	}
	exRoot["Screens"] = screensBytes

	pretty, err := marshalPrettyCRLF(exRoot)
	return pretty, screensAdded, controlsAdded, err
}

// MergeImageRepoJSON losslessly merges incoming imageRepo.imgrepo Images & Folders into existingJSON by Name.
func MergeImageRepoJSON(existingJSON, incomingJSON string) (merged string, imagesAdded int, err error) {
	inTrim := strings.TrimSpace(strings.TrimPrefix(incomingJSON, "\uFEFF"))
	if inTrim == "" {
		return existingJSON, 0, nil
	}

	var inRoot map[string]json.RawMessage
	if err := json.Unmarshal([]byte(inTrim), &inRoot); err != nil {
		return "", 0, fmt.Errorf("parse incoming imageRepo: %w", err)
	}
	var inImages, inFolders []json.RawMessage
	_ = json.Unmarshal(inRoot["Images"], &inImages)
	_ = json.Unmarshal(inRoot["Folders"], &inFolders)
	if len(inImages) == 0 && len(inFolders) == 0 {
		return existingJSON, 0, nil
	}

	exTrim := strings.TrimSpace(strings.TrimPrefix(existingJSON, "\uFEFF"))
	if exTrim == "" {
		pretty, err := marshalPrettyCRLF(inRoot)
		return pretty, len(inImages) + len(inFolders), err
	}

	var exRoot map[string]json.RawMessage
	if err := json.Unmarshal([]byte(exTrim), &exRoot); err != nil {
		return "", 0, fmt.Errorf("parse existing imageRepo: %w", err)
	}
	var exImages, exFolders []json.RawMessage
	_ = json.Unmarshal(exRoot["Images"], &exImages)
	_ = json.Unmarshal(exRoot["Folders"], &exFolders)

	mergeNamed := func(exList, inList []json.RawMessage) ([]json.RawMessage, int) {
		out := make([]json.RawMessage, 0, len(exList)+len(inList))
		byName := make(map[string]int, len(exList))
		for _, item := range exList {
			var obj map[string]json.RawMessage
			if json.Unmarshal(item, &obj) == nil {
				byName[unmarshalStringField(obj["Name"])] = len(out)
			}
			out = append(out, item)
		}
		added := 0
		for _, item := range inList {
			var obj map[string]json.RawMessage
			if json.Unmarshal(item, &obj) != nil {
				continue
			}
			name := unmarshalStringField(obj["Name"])
			if idx, ok := byName[name]; ok {
				out[idx] = item
			} else {
				byName[name] = len(out)
				out = append(out, item)
				added++
			}
		}
		return out, added
	}

	mergedImgs, addI := mergeNamed(exImages, inImages)
	mergedFlds, addF := mergeNamed(exFolders, inFolders)
	imagesAdded = addI + addF

	imBytes, err := marshalCompactRaw(mergedImgs)
	if err != nil {
		return "", 0, err
	}
	flBytes, err := marshalCompactRaw(mergedFlds)
	if err != nil {
		return "", 0, err
	}
	exRoot["Images"] = imBytes
	exRoot["Folders"] = flBytes

	pretty, err := marshalPrettyCRLF(exRoot)
	return pretty, imagesAdded, err
}
