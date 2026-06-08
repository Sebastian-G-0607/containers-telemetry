package main

import (
	"encoding/json"
	"io"
	"math/rand"
	"os"
	"log"
	"os/exec"
	"time"
)

func main() {
	// levantar servicios con docker compose
	log.Println("Iniciando servicios con Docker Compose...")

	cmd := exec.Command("docker", "compose", "up", "-d")

	cmd.Stdout = log.Writer()
	cmd.Stderr = log.Writer()

	if err := cmd.Run(); err != nil {
		log.Fatalf("Error crítico al iniciar Docker Compose: %v", err)
	}

	log.Println("Docker Compose ejecutado correctamente. Iniciando bucle principal...")

	time.Sleep(2 * time.Second)

	// crear el cronjob
	cronjobCmd := exec.Command("./cronjob-bin")
    cronjobCmd.Dir = "cronjob"
    log.Println("Ejecutando cronjob...")
    
    cronjobCmd.Stdout = log.Writer()
    cronjobCmd.Stderr = log.Writer()

    if err := cronjobCmd.Run(); err != nil {
        log.Fatalf("Error al ejecutar el cronjob: %v", err)
    }

	log.Println("Cronjob ejecutado correctamente. Iniciando bucle principal...")

	// instalar los módulos del kernel

	// primero compilar el módulo
	log.Println("Compilando módulo del kernel...")
	makeCmd := exec.Command("make")
	makeCmd.Dir = "kernel-module"

	if err := makeCmd.Run(); err != nil {
		log.Fatalf("Error al compilar el módulo del kernel: %v", err)
	}

	// eliminar el módulo del kernel si ya está instalado
	exec.Command("sudo", "rmmod", "system-processes").Run()

	// luego instalarlo y limpiar archivos de compilación
	log.Println("Instalando módulo del kernel...")
	insmodCmd := exec.Command("sudo", "insmod", "system-processes.ko")
	insmodCmd.Dir = "kernel-module"
	
	if err := insmodCmd.Run(); err != nil {
		log.Fatalf("Error al instalar el módulo del kernel: %v", err)
	}

	makeCleanCmd := exec.Command("make", "clean")
	makeCleanCmd.Dir = "kernel-module"

	if err := makeCleanCmd.Run(); err != nil {
		log.Printf("Error al limpiar archivos de compilación: %v", err)
	}

	// leer el archivo de proc y guardar la información en valkey
	for {
		// leer el archivo de /proc/system-processes
		processes, err := os.Open("/proc/system-processes")
		if err != nil {
			log.Fatalf("Error al abrir el archivo de /proc/system-processes: %v", err)
		}
		defer processes.Close()

		jsonData, err := io.ReadAll(processes)
		if err != nil {
			log.Fatalf("Error al leer el archivo de /proc/system-processes: %v", err)
		}

		var dictProcesses map[string]interface{}

		err = json.Unmarshal(jsonData, &dictProcesses)
		if err != nil {
			log.Fatalf("Error al parsear el JSON de /proc/system-processes: %v", err)
		}

		prettyJSON, err := json.MarshalIndent(dictProcesses, "", "  ")
		if err != nil {
			log.Printf("Error al formatear el mapa: %v", err)
		} else {
			log.Printf("Información de procesos obtenida:\n%s", string(prettyJSON))
		}

		// obtener un número aleatorio entre 20 y 60
		randomNumber := 20 + rand.Intn(41)
		time.Sleep(time.Duration(randomNumber) * time.Second)
	}
}