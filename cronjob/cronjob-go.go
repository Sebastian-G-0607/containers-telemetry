package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	targetPath := "./create-five-containers.sh"

	absPath, errVal := filepath.Abs(targetPath)
	if errVal != nil {
		log.Fatal("Error al obtener la ruta absoluta:", errVal)
	}

	makeFileExecutable(absPath)
	registerCronJob(absPath)
	checkCronStatus()

	log.Println("Cronjob agregado exitosamente")
}

func makeFileExecutable(targetFile string) {
	chmodErr := os.Chmod(targetFile, 0755)
	if chmodErr != nil {
		log.Fatal("Error al hacer el script ejecutable:", chmodErr)
	}
	fmt.Printf("Script %s ahora es ejecutable\n", targetFile)
}

func registerCronJob(fileToSchedule string) {
	scheduleExpr := "*/2 * * * *"
	formattedJob := fmt.Sprintf("%s %s >> %s.log 2>&1", scheduleExpr, fileToSchedule, fileToSchedule)

	currentCron, readErr := exec.Command("crontab", "-l").Output()
	if readErr != nil && !strings.Contains(readErr.Error(), "exit status 1") {
		log.Printf("Aviso al leer crontab: %v", readErr)
	}

	if strings.Contains(string(currentCron), fileToSchedule) {
		log.Printf("El cronjob para %s ya está configurado. No se duplicará.", fileToSchedule)
		return
	}

	cmdRunner := exec.Command("bash", "-c",
		fmt.Sprintf("(crontab -l 2>/dev/null; echo \"%s\") | crontab -", formattedJob))

	cmdOut, execErr := cmdRunner.CombinedOutput()
	if execErr != nil {
		log.Fatalf("Error agregando cronjob: %v\nOutput: %s", execErr, string(cmdOut))
	}

	log.Printf("Cronjob agregado: %s", formattedJob)
}

func checkCronStatus() {
	inspectCmd := exec.Command("crontab", "-l")
	listOut, fetchErr := inspectCmd.CombinedOutput()

	if fetchErr != nil {
		log.Printf("No se pudieron listar cronjobs (puede estar vacío): %v", fetchErr)
	} else {
		log.Printf("=== Cronjobs Actuales ===\n%s=== Fin de Cronjobs ===", string(listOut))
	}
}