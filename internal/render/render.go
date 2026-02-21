package render

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const (
	totalDuration = 12.0
	rapidCutEnd   = 9.0
	hereShotEnd   = 11.0
	photoDuration = 0.55 // seconds per photo in rapid section
	outputWidth   = 1080
	outputHeight  = 1080
	fps           = 30
	borderSize    = 30   // Polaroid white border
	zoomStart     = 1.0  // Ken Burns zoom start scale
	zoomEnd       = 1.15 // Ken Burns zoom end scale (rapid)
	heroZoomEnd   = 1.08 // Slower zoom for hero shot
)

// Render takes a slice of photo paths, a music file path, and an output path,
// then builds and executes the FFmpeg command to create the HIMYM-style intro video.
func Render(photoPaths []string, musicFile string, outputPath string) error {
	if len(photoPaths) < 3 {
		return fmt.Errorf("need at least 3 photos, got %d", len(photoPaths))
	}

	// Sort photos by filename for deterministic ordering
	sort.Strings(photoPaths)

	// Calculate timing
	numRapid := len(photoPaths) - 1
	if numRapid < 1 {
		numRapid = 1
	}
	rapidDur := rapidCutEnd / float64(numRapid)
	if rapidDur < 0.3 {
		rapidDur = 0.3
		numRapid = int(rapidCutEnd / rapidDur)
	}
	if numRapid > len(photoPaths)-1 {
		numRapid = len(photoPaths) - 1
	}

	rapidPhotos := photoPaths[:numRapid]
	heroPhoto := photoPaths[len(photoPaths)-1]

	// Build FFmpeg filter complex
	var inputs []string
	var filterParts []string
	var concatInputs []string

	// --- Rapid-fire photo inputs ---
	for i, photo := range rapidPhotos {
		inputs = append(inputs, "-loop", "1", "-t", fmt.Sprintf("%.2f", rapidDur), "-i", photo)

		// Each photo gets: scale to fill, crop to center, Ken Burns zoom, yellow tint, Polaroid border
		innerW := outputWidth - 2*borderSize
		innerH := outputHeight - 2*borderSize

		// Random pan direction for variety
		panX := "0"
		panY := "0"
		if rand.Intn(2) == 0 {
			panX = fmt.Sprintf("(iw-ow)/2+%d*time/%.2f", rand.Intn(20)-10, rapidDur)
		} else {
			panY = fmt.Sprintf("(ih-oh)/2+%d*time/%.2f", rand.Intn(20)-10, rapidDur)
		}

		filter := fmt.Sprintf(
			"[%d:v]scale=-2:max(%d\\,%d)*2,crop=%d:%d:(iw-%d)/2:(ih-%d)/2,"+
				"zoompan=z='%.2f+%.2f*on/(%d*%.2f)':x='iw/2-(iw/zoom/2)+%s':y='ih/2-(ih/zoom/2)+%s':d=%d*%.2f:s=%dx%d:fps=%d,"+
				"colorbalance=rs=0.15:gs=-0.05:bs=-0.15,"+
				"eq=saturation=1.3:brightness=0.05,"+
				"pad=%d:%d:%d:%d:white,"+
				"setsar=1[v%d]",
			i,
			innerW, innerH,
			innerW, innerH, innerW, innerH,
			zoomStart, zoomEnd-zoomStart, fps, rapidDur,
			panX, panY,
			fps, rapidDur,
			innerW, innerH, fps,
			outputWidth, outputHeight, borderSize, borderSize,
			i,
		)
		filterParts = append(filterParts, filter)
		concatInputs = append(concatInputs, fmt.Sprintf("[v%d]", i))
	}

	// --- Hero shot input ---
	heroIdx := len(rapidPhotos)
	heroDuration := hereShotEnd - rapidCutEnd
	inputs = append(inputs, "-loop", "1", "-t", fmt.Sprintf("%.2f", heroDuration), "-i", heroPhoto)

	innerW := outputWidth - 2*borderSize
	innerH := outputHeight - 2*borderSize

	heroFilter := fmt.Sprintf(
		"[%d:v]scale=-2:max(%d\\,%d)*2,crop=%d:%d:(iw-%d)/2:(ih-%d)/2,"+
			"zoompan=z='%.2f+%.2f*on/(%d*%.2f)':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=%d*%.2f:s=%dx%d:fps=%d,"+
			"colorbalance=rs=0.15:gs=-0.05:bs=-0.15,"+
			"eq=saturation=1.3:brightness=0.05,"+
			"drawtext=text='How I Met':fontfile=/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf:"+
			"fontsize=52:fontcolor=0xF5C518:borderw=2:bordercolor=black:"+
			"x=(w-text_w)/2:y=(h/2)-60:enable='between(t,0.5,%.2f)',"+
			"drawtext=text='Your Mother':fontfile=/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf:"+
			"fontsize=52:fontcolor=0xF5C518:borderw=2:bordercolor=black:"+
			"x=(w-text_w)/2:y=(h/2)+10:enable='between(t,0.8,%.2f)',"+
			"pad=%d:%d:%d:%d:white,"+
			"setsar=1[hero]",
		heroIdx,
		innerW, innerH,
		innerW, innerH, innerW, innerH,
		zoomStart, heroZoomEnd-zoomStart, fps, heroDuration,
		fps, heroDuration,
		innerW, innerH, fps,
		heroDuration, heroDuration,
		outputWidth, outputHeight, borderSize, borderSize,
	)
	filterParts = append(filterParts, heroFilter)
	concatInputs = append(concatInputs, "[hero]")

	// --- Black fade-out ---
	fadeIdx := heroIdx + 1
	fadeDuration := totalDuration - hereShotEnd
	inputs = append(inputs, "-f", "lavfi", "-t", fmt.Sprintf("%.2f", fadeDuration),
		"-i", fmt.Sprintf("color=c=black:s=%dx%d:r=%d", outputWidth, outputHeight, fps))

	fadeFilter := fmt.Sprintf("[%d:v]setsar=1[fade]", fadeIdx)
	filterParts = append(filterParts, fadeFilter)
	concatInputs = append(concatInputs, "[fade]")

	// --- Audio input ---
	audioIdx := fadeIdx + 1
	inputs = append(inputs, "-i", musicFile)

	// --- Concat all video segments ---
	numSegments := len(concatInputs)
	concatFilter := fmt.Sprintf(
		"%s concat=n=%d:v=1:a=0[outv]",
		strings.Join(concatInputs, ""),
		numSegments,
	)
	filterParts = append(filterParts, concatFilter)

	// --- Audio trim & fade ---
	audioFilter := fmt.Sprintf(
		"[%d:a]atrim=0:%.2f,afade=t=out:st=%.2f:d=1.0[outa]",
		audioIdx, totalDuration, totalDuration-1.0,
	)
	filterParts = append(filterParts, audioFilter)

	// Build complete filter_complex
	filterComplex := strings.Join(filterParts, ";\n")

	// Build FFmpeg command
	args := []string{"-y"}
	args = append(args, inputs...)
	args = append(args,
		"-filter_complex", filterComplex,
		"-map", "[outv]",
		"-map", "[outa]",
		"-c:v", "libx264",
		"-preset", "medium",
		"-crf", "18",
		"-c:a", "aac",
		"-b:a", "192k",
		"-movflags", "+faststart",
		"-pix_fmt", "yuv420p",
		"-t", fmt.Sprintf("%.2f", totalDuration),
		outputPath,
	)

	// Ensure output directory exists
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	cmd := exec.Command("ffmpeg", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	fmt.Printf("Running FFmpeg with %d inputs (%d rapid + 1 hero + 1 fade + 1 audio)\n", len(inputs)/3, numRapid)
	fmt.Printf("Filter complex:\n%s\n", filterComplex)

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg failed: %w", err)
	}

	return nil
}

// GetPhotos reads all image files from a directory and returns their paths.
func GetPhotos(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read photo directory: %w", err)
	}

	var photos []string
	imageExts := map[string]bool{
		".jpg": true, ".jpeg": true, ".png": true,
		".webp": true, ".bmp": true, ".tiff": true,
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if imageExts[ext] {
			photos = append(photos, filepath.Join(dir, entry.Name()))
		}
	}

	if len(photos) == 0 {
		return nil, fmt.Errorf("no image files found in %s", dir)
	}

	return photos, nil
}
